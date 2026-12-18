// Locale-aware date/time & numeric formatting. Persian gets the Jalali calendar via
// fa-IR; English keeps the default Gregorian rendering.
import type { Lang } from './i18n'

const dtf = (lang: Lang, opts: Intl.DateTimeFormatOptions) =>
  new Intl.DateTimeFormat(lang === 'fa' ? 'fa-IR' : 'en-US', opts)

export function fmtDate(lang: Lang, value: string | Date | null | undefined): string {
  if (!value) return '—'
  try {
    return dtf(lang, { year: 'numeric', month: 'short', day: 'numeric' }).format(new Date(value))
  } catch {
    return String(value)
  }
}

export function fmtDateTime(lang: Lang, value: string | Date | null | undefined): string {
  if (!value) return '—'
  try {
    return dtf(lang, {
      year: 'numeric',
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    }).format(new Date(value))
  } catch {
    return String(value)
  }
}

export function fmtTime(lang: Lang, value: string | Date | null | undefined): string {
  if (!value) return '—'
  try {
    return dtf(lang, { hour: '2-digit', minute: '2-digit' }).format(new Date(value))
  } catch {
    return String(value)
  }
}

export function fmtNumber(lang: Lang, n: number): string {
  try {
    return new Intl.NumberFormat(lang === 'fa' ? 'fa-IR' : 'en-US').format(n)
  } catch {
    return String(n)
  }
}

export function fmtUptime(lang: Lang, sec?: number): string {
  if (!sec || sec <= 0) return '—'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)

  if (lang === 'fa') {
    if (d > 0) return `${d} روز و ${h} ساعت`
    if (h > 0) return `${h} ساعت و ${m} دقیقه`
    return `${m} دقیقه`
  }

  return d > 0 ? `${d}d ${h}h` : h > 0 ? `${h}h ${m}m` : `${m}m`
}

export function fmtBytes(bytes?: number | null, _lang: Lang = 'fa'): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  const i = Math.floor(Math.log(bytes) / Math.log(1024))
  const idx = Math.min(Math.max(i, 0), units.length - 1)
  const val = bytes / Math.pow(1024, idx)
  const formattedVal = val >= 10 || idx === 0 ? val.toFixed(0) : val.toFixed(2)
  return `${formattedVal} ${units[idx]}`
}

// GB (1 GB = 1024³ bytes) helpers for data-limit inputs.
export function gbToBytes(gb: string): number {
  const n = parseFloat(gb)
  if (Number.isNaN(n) || n <= 0) return 0
  return Math.round(n * 1024 * 1024 * 1024)
}

export function bytesToGb(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0'
  return (bytes / (1024 * 1024 * 1024)).toFixed(2).replace(/\.?0+$/, '')
}


