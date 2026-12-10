// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package mailbox

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func makeTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPackAndParseHandoverDraftWithEntitiesAndImage(t *testing.T) {
	projDir := t.TempDir()
	// Populate biblio entities.
	writeFile(t, filepath.Join(projDir, "biblio/books/widgets/overview.md"), []byte("# Widget Overview\nDetails.\n"))
	writeFile(t, filepath.Join(projDir, "biblio/laws/no_flaky.md"), []byte("# No flaky tests\nAlways deterministic.\n"))
	writeFile(t, filepath.Join(projDir, "biblio/laws/summary.md"), []byte("# Summary\n"))
	writeFile(t, filepath.Join(projDir, "biblio/scratchpad/build-api/prd.md"), []byte("# Build API\nPlan.\n"))
	writeFile(t, filepath.Join(projDir, "biblio/handover/release.md"), []byte("# Release Handover\nReady.\n"))

	draftDir := filepath.Join(projDir, "biblio/mailbox/out/d1")
	writeFile(t, filepath.Join(draftDir, "handover.md"), []byte("# Handover\nTake over widgets.\n"))
	pngBytes := makeTinyPNG(t)
	writeFile(t, filepath.Join(draftDir, "shots/ui.png"), pngBytes)
	dm := DraftManifest{
		V:      1,
		Type:   "handover",
		To:     "Alex",
		Title:  "Widgets handover",
		Intent: "Hand over widgets status and screenshot.",
		Parts: []DraftPart{
			{Name: "handover.md", Summary: "Main handover notes"},
			{Name: "shots/ui.png", Summary: "UI screenshot"},
		},
		Entities: []DraftEntity{
			{Kind: "book", Name: "widgets"},
			{Kind: "law", Name: "no_flaky"},
			{Kind: "task", Name: "build-api"},
			{Kind: "handover", Name: "release"},
		},
	}
	dmBytes, _ := json.Marshal(dm)
	writeFile(t, filepath.Join(draftDir, "manifest.json"), dmBytes)

	zipBytes, lm, _, err := PackDraft(projDir, draftDir)
	if err != nil {
		t.Fatalf("PackDraft: %v", err)
	}
	if !bytes.HasPrefix(zipBytes, zipMagic) {
		t.Fatal("packed payload missing ZIP magic")
	}
	if len(lm.Parts) != 6 {
		t.Fatalf("expected 6 parts (2 draft + 4 copied entities), got %d: %+v", len(lm.Parts), lm.Parts)
	}

	// Verify image was stored uncompressed (Store).
	zr, err := zip.NewReader(bytes.NewReader(zipBytes), int64(len(zipBytes)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name == "shots/ui.png" && f.Method != zip.Store {
			t.Errorf("image part stored with method %d, want Store (%d)", f.Method, zip.Store)
		}
	}

	parsed, err := ParseLetter(zipBytes)
	if err != nil {
		t.Fatalf("ParseLetter: %v", err)
	}
	if parsed.Manifest.Title != "Widgets handover" || parsed.Manifest.Type != "handover" {
		t.Fatalf("unexpected parsed manifest: %+v", parsed.Manifest)
	}
	if !bytes.Equal(parsed.Data["shots/ui.png"], pngBytes) {
		t.Fatal("roundtripped image bytes differ")
	}

	// Unpack into biblio/mailbox/in/<mailID>/ and read part back.
	mailID := NewMailID()
	env := Envelope{
		Transport: "link",
		Kind:      "letter",
		From:      NewMailID(),
		FromLabel: "Sender",
		SentAt:    time.Now().UTC(),
	}
	if _, err := UnpackToDir(projDir, mailID, zipBytes, env); err != nil {
		t.Fatalf("UnpackToDir: %v", err)
	}
	part, err := ReadInboxPart(projDir, mailID, "handover.md")
	if err != nil {
		t.Fatalf("ReadInboxPart text: %v", err)
	}
	if part.Kind != "text" || !strings.Contains(part.Text, "Take over widgets.") {
		t.Fatalf("unexpected text part: %+v", part)
	}
	imgPart, err := ReadInboxPart(projDir, mailID, "shots/ui.png")
	if err != nil {
		t.Fatalf("ReadInboxPart image: %v", err)
	}
	if imgPart.Kind != "image" || imgPart.MediaType != "image/png" || imgPart.DataBase64 == "" {
		t.Fatalf("unexpected image part: %+v", imgPart)
	}
}

func TestPackDraftValidationFailures(t *testing.T) {
	t.Run("missing root file for handover", func(t *testing.T) {
		projDir := t.TempDir()
		draftDir := filepath.Join(projDir, "biblio/mailbox/out/d1")
		writeFile(t, filepath.Join(draftDir, "notes.md"), []byte("hi"))
		dm, _ := json.Marshal(DraftManifest{
			V:      1,
			Type:   "handover",
			Title:  "Bad handover",
			Intent: "Missing handover.md",
			Parts:  []DraftPart{{Name: "notes.md", Summary: "Notes"}},
		})
		writeFile(t, filepath.Join(draftDir, "manifest.json"), dm)
		if _, _, _, err := PackDraft(projDir, draftDir); err == nil {
			t.Fatal("expected error for handover missing handover.md")
		}
	})

	t.Run("missing root file for question", func(t *testing.T) {
		projDir := t.TempDir()
		draftDir := filepath.Join(projDir, "biblio/mailbox/out/d1")
		writeFile(t, filepath.Join(draftDir, "notes.md"), []byte("hi"))
		dm, _ := json.Marshal(DraftManifest{
			V:      1,
			Type:   "question",
			Title:  "Bad question",
			Intent: "Missing question.md",
			Parts:  []DraftPart{{Name: "notes.md", Summary: "Notes"}},
		})
		writeFile(t, filepath.Join(draftDir, "manifest.json"), dm)
		if _, _, _, err := PackDraft(projDir, draftDir); err == nil {
			t.Fatal("expected error for question missing question.md")
		}
	})

	t.Run("pointer outside project", func(t *testing.T) {
		projDir := t.TempDir()
		outsideDir := t.TempDir()
		writeFile(t, filepath.Join(outsideDir, "manifest.json"), []byte(`{"v":1,"title":"x","intent":"y","parts":[]}`))
		if _, _, _, err := PackDraft(projDir, outsideDir); err == nil {
			t.Fatal("expected error for draft outside project")
		}

		draftDir := filepath.Join(projDir, "biblio/mailbox/out/d1")
		dm, _ := json.Marshal(DraftManifest{
			V:      1,
			Title:  "Escape",
			Intent: "Try path escape",
			Parts:  []DraftPart{{Name: "../../secret.txt", Summary: "Escape"}},
		})
		writeFile(t, filepath.Join(draftDir, "manifest.json"), dm)
		if _, _, _, err := PackDraft(projDir, draftDir); err == nil {
			t.Fatal("expected error for part escaping draft dir")
		}

		dm2, _ := json.Marshal(DraftManifest{
			V:        1,
			Title:    "Escape entity",
			Intent:   "Try entity escape",
			Parts:    []DraftPart{{Name: "a.md", Summary: "A"}},
			Entities: []DraftEntity{{Kind: "law", Name: "../outside"}},
		})
		writeFile(t, filepath.Join(draftDir, "a.md"), []byte("ok"))
		writeFile(t, filepath.Join(draftDir, "manifest.json"), dm2)
		if _, _, _, err := PackDraft(projDir, draftDir); err == nil {
			t.Fatal("expected error for entity name escaping biblio")
		}
	})

	t.Run("symlinked letter and file refused", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlinks require privileges on windows")
		}
		projDir := t.TempDir()
		outside := filepath.Join(t.TempDir(), "secret.md")
		writeFile(t, outside, []byte("secret"))

		draftDir := filepath.Join(projDir, "biblio/mailbox/out/d-file")
		if err := os.MkdirAll(draftDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(draftDir, "part.md")); err != nil {
			t.Fatal(err)
		}
		dm, _ := json.Marshal(DraftManifest{
			V:      1,
			Title:  "Symlink file",
			Intent: "Test symlink file",
			Parts:  []DraftPart{{Name: "part.md", Summary: "Linked"}},
		})
		writeFile(t, filepath.Join(draftDir, "manifest.json"), dm)
		if _, _, _, err := PackDraft(projDir, draftDir); err == nil {
			t.Fatal("expected error for symlinked part file")
		}

		realDraft := filepath.Join(t.TempDir(), "real-draft")
		writeFile(t, filepath.Join(realDraft, "a.md"), []byte("hi"))
		dm2, _ := json.Marshal(DraftManifest{
			V:      1,
			Title:  "Symlink dir",
			Intent: "Test symlink dir",
			Parts:  []DraftPart{{Name: "a.md", Summary: "A"}},
		})
		writeFile(t, filepath.Join(realDraft, "manifest.json"), dm2)
		linkDraft := filepath.Join(projDir, "biblio/mailbox/out/d-link")
		if err := os.Symlink(realDraft, linkDraft); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := PackDraft(projDir, linkDraft); err == nil {
			t.Fatal("expected error for symlinked draft dir")
		}
	})

	t.Run("summary.md law entity refused", func(t *testing.T) {
		projDir := t.TempDir()
		writeFile(t, filepath.Join(projDir, "biblio/laws/summary.md"), []byte("# All laws"))
		draftDir := filepath.Join(projDir, "biblio/mailbox/out/d1")
		writeFile(t, filepath.Join(draftDir, "a.md"), []byte("hi"))
		dm, _ := json.Marshal(DraftManifest{
			V:        1,
			Title:    "Bad entity",
			Intent:   "Try index file",
			Parts:    []DraftPart{{Name: "a.md", Summary: "A"}},
			Entities: []DraftEntity{{Kind: "law", Name: "summary"}},
		})
		writeFile(t, filepath.Join(draftDir, "manifest.json"), dm)
		if _, _, _, err := PackDraft(projDir, draftDir); err == nil {
			t.Fatal("expected error when packing laws/summary.md")
		}
	})
}

func TestParsePlainUTF8Fallback(t *testing.T) {
	raw := []byte("# Quick Update\n\nEverything is green.\n")
	parsed, err := ParseLetter(raw)
	if err != nil {
		t.Fatalf("ParseLetter plain: %v", err)
	}
	if !parsed.Plain {
		t.Fatal("expected Plain=true")
	}
	if parsed.Manifest.Title != "Quick Update" {
		t.Fatalf("got title %q, want Quick Update", parsed.Manifest.Title)
	}
	if len(parsed.Manifest.Parts) != 1 || parsed.Manifest.Parts[0].Name != "letter.md" {
		t.Fatalf("unexpected parts: %+v", parsed.Manifest.Parts)
	}
	if string(parsed.Data["letter.md"]) != string(raw) {
		t.Fatal("plain data mismatch")
	}
}
