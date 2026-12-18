import type { ReactNode } from 'react'

// Section groups related content under a titled header with a hairline divider.
// Use it for forms and settings instead of wrapping every block in a card.
export function Section({
  title,
  description,
  actions,
  children,
  className = '',
}: {
  title?: string
  description?: ReactNode
  actions?: ReactNode
  children: ReactNode
  className?: string
}) {
  return (
    <section className={`border-b border-[var(--color-border)] pb-6 last:border-b-0 last:pb-0 ${className}`}>
      {(title || description || actions) && (
        <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
          <div>
            {title && <h2 className="text-sm font-semibold tracking-tight text-[var(--color-ink)]">{title}</h2>}
            {description && <p className="mt-1 text-xs leading-5 text-[var(--color-ink-3)]">{description}</p>}
          </div>
          {actions && <div className="flex items-center gap-2">{actions}</div>}
        </div>
      )}
      {children}
    </section>
  )
}
