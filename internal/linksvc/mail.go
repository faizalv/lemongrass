// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package linksvc

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"time"

	"github.com/faizalv/lemongrass/internal/link"
	"github.com/faizalv/lemongrass/internal/linksync"
	"github.com/faizalv/lemongrass/internal/mailbox"
	"github.com/faizalv/lemongrass/internal/project"
)

// RefreshProjects maps local registered projects with git origins to Link postcodes
// (creating missing postcodes with 409 reuse) and sends an updated WS `serve` frame.
func (s *Service) RefreshProjects(ctx context.Context) ([]PostcodeView, error) {
	client, cfg, err := s.requireClient()
	if err != nil {
		return nil, err
	}
	projects, err := s.projects()
	if err != nil {
		return nil, fmt.Errorf("linksvc: listing projects: %w", err)
	}
	existing, err := client.ListPostcodes(ctx)
	if err != nil {
		return nil, err
	}
	byUpstream := make(map[string]link.Postcode, len(existing))
	byID := make(map[string]link.Postcode, len(existing))
	for _, pc := range existing {
		byID[pc.ID] = pc
		if pc.Upstream != "" {
			byUpstream[pc.Upstream] = pc
		}
	}

	served := make([]string, 0, len(projects))
	projToPostcode := make(map[string]string, len(projects))
	postcodeToProj := make(map[string]string, len(projects))

	for _, p := range projects {
		origin := s.originOf(p.Path)
		if origin == "" {
			continue
		}
		pc, ok := byUpstream[origin]
		if !ok {
			created, _, err := client.CreatePostcode(ctx, p.Name, origin)
			if err != nil {
				log.Printf("linksvc: creating postcode for %s: %v", p.Name, err)
				continue
			}
			pc = created
			byUpstream[origin] = pc
			byID[pc.ID] = pc
		}
		projToPostcode[p.ID] = pc.ID
		postcodeToProj[pc.ID] = p.ID
		if !slices.Contains(served, pc.ID) {
			served = append(served, pc.ID)
		}
	}

	s.mu.Lock()
	s.state.ProjectPostcodes = projToPostcode
	s.servedPostcodes = served
	s.postcodeProjects = postcodeToProj
	_ = saveDeviceState(s.statePath, s.state)
	ws := s.ws
	s.mu.Unlock()

	if ws != nil && cfg.Configured() {
		_ = ws.SendFrame(link.MailboxFrame{Type: link.FrameServe, Postcodes: served})
	}

	return s.buildPostcodeViews(byID, postcodeToProj), nil
}

func (s *Service) ensureProjectPostcode(ctx context.Context, proj project.Project) (PostcodeView, error) {
	client, _, err := s.requireClient()
	if err != nil {
		return PostcodeView{}, err
	}
	origin := s.originOf(proj.Path)
	if origin == "" {
		return PostcodeView{}, errors.New("linksvc: project has no git origin remote")
	}
	pc, _, err := client.CreatePostcode(ctx, proj.Name, origin)
	if err != nil {
		return PostcodeView{}, err
	}
	s.mu.Lock()
	s.state.ProjectPostcodes[proj.ID] = pc.ID
	s.postcodeProjects[pc.ID] = proj.ID
	if !slices.Contains(s.servedPostcodes, pc.ID) {
		s.servedPostcodes = append(s.servedPostcodes, pc.ID)
	}
	served := slices.Clone(s.servedPostcodes)
	_ = saveDeviceState(s.statePath, s.state)
	ws := s.ws
	s.mu.Unlock()

	if ws != nil {
		_ = ws.SendFrame(link.MailboxFrame{Type: link.FrameServe, Postcodes: served})
	}
	shared := pc.SharedWith
	if shared == nil {
		shared = []string{}
	}
	return PostcodeView{
		ID:         pc.ID,
		Label:      pc.Label,
		Upstream:   pc.Upstream,
		SharedWith: shared,
		ProjectID:  proj.ID,
	}, nil
}

func (s *Service) buildPostcodeViews(byID map[string]link.Postcode, postcodeToProj map[string]string) []PostcodeView {
	out := make([]PostcodeView, 0, len(byID))
	for _, pc := range byID {
		shared := pc.SharedWith
		if shared == nil {
			shared = []string{}
		}
		out = append(out, PostcodeView{
			ID:         pc.ID,
			Label:      pc.Label,
			Upstream:   pc.Upstream,
			SharedWith: shared,
			ProjectID:  postcodeToProj[pc.ID],
		})
	}
	slices.SortFunc(out, func(a, b PostcodeView) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return out
}

func (s *Service) handleWSFrame(frame link.MailboxFrame) {
	switch frame.Type {
	case link.FrameMail:
		if frame.Mail != nil {
			go s.handleInboundMail(*frame.Mail)
		}
	case link.FrameError:
		log.Printf("linksvc: server error frame: %s", frame.Error)
		s.mu.Lock()
		s.lastErr = frame.Error
		s.mu.Unlock()
	}
}

func (s *Service) handleInboundMail(hdr link.MailHeader) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	client, cfg, err := s.requireClient()
	if err != nil {
		return
	}
	if err := hdr.Validate(); err != nil {
		log.Printf("linksvc: ignoring invalid mail header %s: %v", hdr.ID, err)
		return
	}
	if hdr.ToPostcode == "" {
		return
	}
	proj, ok := s.projectForPostcode(hdr.ToPostcode)
	if !ok {
		return
	}

	// Fetch payload; 404 means delivery already closed on another device, skip silently.
	payload, err := client.FetchMailPayload(ctx, hdr.ID)
	if err != nil {
		if link.IsStatus(err, http.StatusNotFound) {
			return
		}
		log.Printf("linksvc: fetching payload %s: %v", hdr.ID, err)
		return
	}
	// Size or hash mismatch is a transient transfer error: do not file and do not ack.
	if int64(len(payload)) != hdr.PayloadSize || len(payload) > link.MaxMailSize || link.HashContent(payload) != hdr.PayloadHash {
		log.Printf("linksvc: payload integrity mismatch for %s, skipping ack for retry", hdr.ID)
		return
	}

	switch hdr.Kind {
	case link.MailLetter:
		s.handleInboundLetter(ctx, client, cfg, proj, hdr, payload)
	case link.MailQuestion:
		s.handleInboundQuestion(ctx, client, cfg, proj, hdr, payload)
	case link.MailReceipt:
		s.handleInboundReceipt(ctx, client, proj, hdr, payload)
	}
}

func (s *Service) handleInboundLetter(ctx context.Context, client *link.Client, cfg link.DeviceConfig, proj project.Project, hdr link.MailHeader, payload []byte) {
	// Verify sender is own account or a paired contact (standard.md Section 7.1).
	fromLabel := hdr.From
	if hdr.From != cfg.AccountID {
		contacts, err := client.ListContacts(ctx)
		if err != nil {
			log.Printf("linksvc: checking contact for mail %s: %v", hdr.ID, err)
			return
		}
		paired := false
		for _, c := range contacts {
			if c.Contact.Peer == hdr.From && c.Paired {
				paired = true
				if c.Name != "" {
					fromLabel = c.Name
				} else if c.Email != "" {
					fromLabel = c.Email
				}
				break
			}
		}
		if !paired {
			s.recordRejection(hdr.ID, proj.ID, hdr.From, "sender is not a paired contact")
			s.ackMail(ctx, client, hdr.ID)
			return
		}
	} else if cfg.AccountName != "" {
		fromLabel = cfg.AccountName
	}

	// Validate letter format (standard.md Section 7.3).
	if _, err := mailbox.ParseLetter(payload); err != nil {
		s.recordRejection(hdr.ID, proj.ID, fromLabel, err.Error())
		s.ackMail(ctx, client, hdr.ID)
		return
	}

	env := mailbox.Envelope{
		V:            mailbox.LetterFormatVersion,
		MailID:       hdr.ID,
		Transport:    "link",
		Kind:         "letter",
		From:         hdr.From,
		FromLabel:    fromLabel,
		FromPostcode: hdr.FromPostcode,
		ToPostcode:   hdr.ToPostcode,
		InReplyTo:    hdr.InReplyTo,
		SentAt:       hdr.CreatedAt.UTC(),
		PayloadHash:  hdr.PayloadHash,
	}
	if _, err := mailbox.UnpackToDir(proj.Path, hdr.ID, payload, env); err != nil {
		log.Printf("linksvc: unpacking mail %s: %v", hdr.ID, err)
		return
	}

	s.markUnread(proj.ID, hdr.ID)
	s.ackMail(ctx, client, hdr.ID)
	s.sendAppHint(map[string]any{
		"op":           "link_hint",
		"kind":         "mail",
		"project_id":   proj.ID,
		"project_name": proj.Name,
		"mail_id":      hdr.ID,
	})
}

func (s *Service) handleInboundQuestion(ctx context.Context, client *link.Client, cfg link.DeviceConfig, proj project.Project, hdr link.MailHeader, payload []byte) {
	if hdr.From != cfg.AccountID || hdr.FromGrant == "" {
		s.recordRejection(hdr.ID, proj.ID, hdr.From, "unexpected reader question sender")
		s.ackMail(ctx, client, hdr.ID)
		return
	}
	var q link.ReaderQuestion
	if err := link.Decode(payload, &q); err != nil {
		s.recordRejection(hdr.ID, proj.ID, hdr.FromGrant, "malformed reader question: "+err.Error())
		s.ackMail(ctx, client, hdr.ID)
		return
	}
	env := mailbox.Envelope{
		V:           mailbox.LetterFormatVersion,
		MailID:      hdr.ID,
		Transport:   "link",
		Kind:        "question",
		From:        q.GrantID,
		FromLabel:   q.GrantLabel,
		ToPostcode:  hdr.ToPostcode,
		FromGrant:   hdr.FromGrant,
		InReplyTo:   hdr.InReplyTo,
		SentAt:      hdr.CreatedAt.UTC(),
		PayloadHash: hdr.PayloadHash,
	}
	title := "Reply from " + q.GrantLabel
	if q.GrantLabel == "" {
		title = "Reply from reader"
	}
	if _, err := mailbox.WriteReplyToDir(proj.Path, hdr.ID, title, q.Question, env); err != nil {
		log.Printf("linksvc: filing reader reply %s: %v", hdr.ID, err)
		return
	}

	s.markUnread(proj.ID, hdr.ID)
	s.ackMail(ctx, client, hdr.ID)
	s.sendAppHint(map[string]any{
		"op":           "link_hint",
		"kind":         "reply",
		"project_id":   proj.ID,
		"project_name": proj.Name,
		"mail_id":      hdr.ID,
	})
}

func (s *Service) handleInboundReceipt(ctx context.Context, client *link.Client, proj project.Project, hdr link.MailHeader, payload []byte) {
	var r link.Receipt
	if err := link.Decode(payload, &r); err != nil {
		s.ackMail(ctx, client, hdr.ID)
		return
	}
	from := hdr.FromGrant
	if from == "" {
		from = hdr.From
	}
	rec := mailbox.ReceiptRecord{
		V:      mailbox.LetterFormatVersion,
		MailID: r.MailID,
		Kind:   string(r.Kind),
		Parts:  r.Parts,
		At:     r.At.UTC(),
		From:   from,
	}
	if err := mailbox.WriteReceiptRecord(proj.Path, r.MailID, hdr.ID, rec); err != nil {
		log.Printf("linksvc: writing receipt %s for %s: %v", hdr.ID, r.MailID, err)
		return
	}
	s.ackMail(ctx, client, hdr.ID)
	s.sendAppHint(map[string]any{
		"op":           "link_hint",
		"kind":         "receipt",
		"project_id":   proj.ID,
		"project_name": proj.Name,
		"mail_id":      r.MailID,
	})
}

func (s *Service) ackMail(ctx context.Context, client *link.Client, mailID string) {
	s.mu.Lock()
	ws := s.ws
	s.mu.Unlock()
	if ws != nil {
		if err := ws.SendFrame(link.MailboxFrame{Type: link.FrameAck, MailID: mailID}); err == nil {
			return
		}
	}
	if err := client.AckMail(ctx, mailID); err != nil {
		log.Printf("linksvc: acking mail %s: %v", mailID, err)
	}
}

func (s *Service) markUnread(projectID, mailID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next, added := addUnique(s.state.Unread[projectID], mailID); added {
		s.state.Unread[projectID] = next
		_ = saveDeviceState(s.statePath, s.state)
	}
}

func (s *Service) recordRejection(mailID, projectID, from, reason string) {
	s.mu.Lock()
	s.state.Notices = append(s.state.Notices, RejectionNotice{
		MailID:    mailID,
		ProjectID: projectID,
		From:      from,
		Reason:    reason,
		At:        time.Now().UTC(),
	})
	_ = saveDeviceState(s.statePath, s.state)
	s.mu.Unlock()
	s.sendAppHint(map[string]any{"op": "link_hint", "kind": "status"})
}

func (s *Service) projectForPostcode(postcode string) (project.Project, bool) {
	s.mu.Lock()
	projID := s.postcodeProjects[postcode]
	s.mu.Unlock()
	if projID == "" {
		return project.Project{}, false
	}
	projs, err := s.projects()
	if err != nil {
		return project.Project{}, false
	}
	for _, p := range projs {
		if p.ID == projID {
			return p, true
		}
	}
	return project.Project{}, false
}

func (s *Service) handleMailSend(ctx context.Context, req request) (string, time.Time, error) {
	client, cfg, err := s.requireClient()
	if err != nil {
		return "", time.Time{}, err
	}
	if req.ProjectID == "" || req.DraftID == "" {
		return "", time.Time{}, errors.New("linksvc: project_id and draft_id are required")
	}
	proj, err := s.findProject(req.ProjectID)
	if err != nil {
		return "", time.Time{}, err
	}
	s.mu.Lock()
	fromPC := s.state.ProjectPostcodes[proj.ID]
	s.mu.Unlock()
	if fromPC == "" {
		pv, err := s.ensureProjectPostcode(ctx, proj)
		if err != nil {
			return "", time.Time{}, err
		}
		fromPC = pv.ID
	}

	draftDir := filepath.Join(proj.Path, "biblio", "mailbox", "out", req.DraftID)
	zipBytes, manifest, draft, err := mailbox.PackDraft(proj.Path, draftDir)
	if err != nil {
		return "", time.Time{}, err
	}

	mailID := link.NewID()
	now := time.Now().UTC()
	hdr := link.MailHeader{
		Versioned:    link.Current(),
		ID:           mailID,
		From:         cfg.AccountID,
		FromDevice:   cfg.DeviceID,
		Kind:         link.MailLetter,
		InReplyTo:    draft.InReplyTo,
		CreatedAt:    now,
		PayloadSize:  int64(len(zipBytes)),
		PayloadHash:  link.HashContent(zipBytes),
		FromPostcode: fromPC,
	}

	rec := mailbox.SentRecord{
		V:            mailbox.LetterFormatVersion,
		MailID:       mailID,
		Transport:    "link",
		FromPostcode: fromPC,
		ToType:       req.ToType,
		ToLabel:      req.ToLabel,
		InReplyTo:    draft.InReplyTo,
		SentAt:       now,
		DraftID:      req.DraftID,
		Manifest:     manifest,
	}

	switch req.ToType {
	case "contact":
		if !link.ValidID(req.ToAccount) || !link.ValidPostcode(req.ToPostcode) {
			return "", time.Time{}, errors.New("linksvc: to_account and to_postcode are required for contact mail")
		}
		hdr.To = req.ToAccount
		hdr.ToPostcode = req.ToPostcode
		rec.ToID = req.ToAccount
		rec.ToPostcode = req.ToPostcode
		if rec.ToLabel == "" {
			rec.ToLabel = req.ToAccount
		}
	case "reader":
		if !link.ValidID(req.ToGrant) {
			return "", time.Time{}, errors.New("linksvc: to_grant is required for reader mail")
		}
		hdr.To = cfg.AccountID
		hdr.ToGrant = req.ToGrant
		rec.ToID = req.ToGrant
		rec.ToGrant = req.ToGrant
		if rec.ToLabel == "" {
			rec.ToLabel = req.ToGrant
		}
	default:
		return "", time.Time{}, fmt.Errorf("linksvc: invalid to_type %q", req.ToType)
	}

	sentHdr, err := client.SendMail(ctx, hdr, zipBytes)
	if err != nil {
		return "", time.Time{}, err
	}
	rec.SentAt = sentHdr.CreatedAt.UTC()
	if err := mailbox.WriteSentRecord(proj.Path, rec); err != nil {
		return "", time.Time{}, err
	}
	return sentHdr.ID, rec.SentAt, nil
}

func (s *Service) handleMailMarkRead(ctx context.Context, projectID, mailID string) error {
	if !link.ValidID(mailID) {
		return errors.New("linksvc: invalid mail_id")
	}
	s.mu.Lock()
	if next, changed := removeVal(s.state.Unread[projectID], mailID); changed {
		if len(next) == 0 {
			delete(s.state.Unread, projectID)
		} else {
			s.state.Unread[projectID] = next
		}
	}
	alreadySent := s.state.ReadReceiptSent[mailID]
	s.state.ReadReceiptSent[mailID] = true
	_ = saveDeviceState(s.statePath, s.state)
	ws := s.ws
	s.mu.Unlock()

	if alreadySent {
		return nil
	}
	// Check whether this inbox item is a Link letter (reader questions get no read receipts).
	if proj, err := s.findProject(projectID); err == nil {
		items := mailbox.ListInbox([]project.Project{proj}, nil)
		for _, item := range items {
			if item.MailID == mailID && (item.Transport != "link" || item.Kind != "letter") {
				return nil
			}
		}
	}
	if ws != nil {
		if err := ws.SendFrame(link.MailboxFrame{Type: link.FrameRead, MailID: mailID}); err == nil {
			return nil
		}
	}
	if client, _, err := s.requireClient(); err == nil {
		_ = client.ReadMail(ctx, mailID)
	}
	return nil
}

// originOf returns the normalized git origin for projectPath using the pluggable hook.
func (s *Service) originOf(projectPath string) string {
	if s.gitOrigin != nil {
		return s.gitOrigin(projectPath)
	}
	return linksync.GitOrigin(projectPath)
}
