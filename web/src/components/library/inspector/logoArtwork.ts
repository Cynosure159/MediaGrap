import type { SidecarAsset } from '@/api/types'

export function logoArtworkKind(asset: SidecarAsset): 'clearlogo' | 'logo' | undefined {
  if (asset.kind !== 'image') return
  const filename = asset.relativePath.split('/').pop()?.toLowerCase() || ''
  const stem = filename.replace(/\.[^.]+$/, '')
  if (stem.startsWith('clearlogo.')) return 'clearlogo'
  if (stem.startsWith('logo.')) return 'logo'
  const token = stem.split(/[._-]/).pop()
  if (token === 'logo' || token === 'clearlogo') return token
}
