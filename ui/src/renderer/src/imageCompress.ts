// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

import { isCompressible, scaledSize, WEBP_QUALITY } from './mediaDrop'

// Scales a raster image down to the long-edge limit and re-encodes it as WebP, so a copied photo
// or screenshot does not sit in biblio/ at full camera resolution. The original comes back when
// the image cannot be decoded or the result is not smaller, so a small PNG never grows.
export async function compressImage(file: File): Promise<File> {
  if (!isCompressible(file.type)) return file
  let bitmap: ImageBitmap
  try {
    // Applies EXIF orientation, so a rotated camera photo stays upright once the tag is gone.
    bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' })
  } catch {
    return file
  }
  try {
    const { width, height } = scaledSize(bitmap.width, bitmap.height)
    const canvas = new OffscreenCanvas(width, height)
    const context = canvas.getContext('2d')
    if (!context) return file
    context.imageSmoothingQuality = 'high'
    context.drawImage(bitmap, 0, 0, width, height)
    const blob = await canvas.convertToBlob({ type: 'image/webp', quality: WEBP_QUALITY })
    if (blob.type !== 'image/webp' || blob.size >= file.size) return file
    const base = file.name.replace(/\.[^.]*$/, '') || 'image'
    return new File([blob], `${base}.webp`, { type: 'image/webp' })
  } catch {
    return file
  } finally {
    bitmap.close()
  }
}
