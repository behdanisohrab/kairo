import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'

const tones: Record<string, { bg: string; fg: string }> = {
  default: { bg: 'bg-[var(--color-raised)]', fg: 'text-[var(--color-ink-2)]' },
  brand: { bg: 'bg-[var(--color-brand-soft)]', fg: 'text-[var(--color-brand)]' },
  emerald: { bg: 'bg-[var(--color-emerald-soft)]', fg: 'text-[var(--color-emerald)]' },
  amber: { bg: 'bg-[var(--color-amber-soft)]', fg: 'text-[var(--color-amber)]' },
  rose: { bg: 'bg-[var(--color-rose-soft)]', fg: 'text-[var(--color-rose)]' },
  violet: { bg: 'bg-[var(--color-violet-soft)]', fg: 'text-[var(--color-violet)]' },
}

// StatCard is one metric with a label, value, optional hint and icon. It may be
// a link when the metric leads to a detail page.
export function StatCard({
  label,
  value,
  hint,
  icon,
  tone = 'default',
  to,
  action,
}: {
  label: string
  value: ReactNode
  hint?: ReactNode
  icon?: ReactNode
  tone?: keyof typeof tones
  to?: string
  action?: ReactNode
}) {
  const t = tones[tone] ?? tones.default
  const body = (
    <div className="card p-4 sm:p-5">
      <div className="flex items-start justify-between gap-3">
        <div className="text-xs font-semibold uppercase tracking-wide text-[var(--color-ink-4)]">{label}</div>
        {icon && <div className={`grid h-8 w-8 shrink-0 place-items-center rounded-lg border border-[var(--color-border)] ${t.bg} ${t.fg}`}>{icon}</div>}
      </div>
      <div className="mono mt-2 text-2xl font-semibold leading-none tracking-[-0.03em] text-[var(--color-ink)]">{value}</div>
      {hint && <div className="mt-2 truncate text-xs text-[var(--color-ink-3)]">{hint}</div>}
      {action && <div className="mt-2 text-xs">{action}</div>}
    </div>
  )
  if (!to) return body
  return (
    <Link to={to} className="block no-underline transition hover:-translate-y-0.5">
      {body}
    </Link>
  )
}
