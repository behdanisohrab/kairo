import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { TrafficBucket } from '../../api'
import { useI18n } from '../../lib/i18n'
import { fmtBytes, fmtDateTime, fmtNumber } from '../../lib/fmt'

interface Props {
  buckets: TrafficBucket[]
  height?: number
  label?: string
}

const MIN_CHART_WIDTH = 280

function useContainerWidth(minWidth: number) {
  const ref = useRef<HTMLDivElement | null>(null)
  const [width, setWidth] = useState(0)

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const update = () => setWidth(Math.max(minWidth, Math.floor(el.clientWidth)))
    update()
    if (typeof ResizeObserver === 'undefined') {
      window.addEventListener('resize', update)
      return () => window.removeEventListener('resize', update)
    }
    const ro = new ResizeObserver(update)
    ro.observe(el)
    return () => ro.disconnect()
  }, [minWidth])

  return { ref, width }
}

function compactNumber(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(n >= 10_000_000 ? 0 : 1)}M`
  if (n >= 1_000) return `${(n / 1_000).toFixed(n >= 10_000 ? 0 : 1)}k`
  return String(n)
}

function bucketLabel(bucket: string): string {
  if (bucket.includes('T')) return `${bucket.slice(11, 13)}:00`
  const [, m, d] = bucket.slice(0, 10).split('-')
  return `${m}/${d}`
}

function bucketTitle(bucket: string): string {
  if (bucket.includes('T')) return `${bucket.slice(0, 10)} ${bucket.slice(11, 16)} UTC`
  return `${bucket} UTC`
}

export default function BarChart({ buckets, height = 220, label }: Props) {
  const { lang, t } = useI18n()
  const { ref, width } = useContainerWidth(MIN_CHART_WIDTH)
  const [hovered, setHovered] = useState<number | null>(null)

  const max = useMemo(() => Math.max(1, ...buckets.map((b) => b.count)), [buckets])
  const totalCount = useMemo(() => buckets.reduce((acc, b) => acc + b.count, 0), [buckets])
  const totalBytes = useMemo(() => buckets.reduce((acc, b) => acc + (b.total_bytes ?? 0), 0), [buckets])

  const plot = useMemo(() => {
    const padLeft = 40
    const padRight = 8
    const padTop = 10
    const padBottom = 26
    const plotW = Math.max(40, width - padLeft - padRight)
    const plotH = Math.max(40, height - padTop - padBottom)
    const slot = plotW / Math.max(1, buckets.length)
    const barW = Math.max(2, Math.min(28, slot * 0.62))
    const maxLabels = plotW < 420 ? 5 : plotW < 760 ? 8 : 12
    const labelEvery = buckets.length <= maxLabels ? 1 : Math.ceil(buckets.length / maxLabels)
    return { padLeft, padTop, padBottom, plotW, plotH, slot, barW, labelEvery }
  }, [width, height, buckets.length])

  if (buckets.length === 0) {
    return (
      <div className="py-12 text-center text-sm text-[var(--color-ink-3)]">
        {label || t('common.noData')}
      </div>
    )
  }

  const active = hovered !== null ? buckets[hovered] : null
  const yTicks = [0, 0.5, 1].map((r) => ({ r, value: Math.round(max * r) }))
  const topY = plot.padTop
  const baselineY = plot.padTop + plot.plotH

  return (
    <div ref={ref} className="w-full select-none">
      <div className="mb-2 flex min-h-[26px] flex-wrap items-center justify-between gap-2 px-1 text-xs">
        {active ? (
          <div className="flex flex-wrap items-center gap-2">
            <span className="h-2 w-2 rounded-full bg-[var(--color-brand)]" />
            <span className="font-semibold text-[var(--color-ink)]">
              {fmtNumber(lang, active.count)} {t('traffic.requests')}
            </span>
            <span className="text-[var(--color-ink-3)]">· {fmtBytes(active.total_bytes ?? 0, lang)}</span>
            <span className="text-[var(--color-ink-4)]">({bucketTitle(active.bucket)})</span>
          </div>
        ) : (
          <div className="flex flex-wrap items-center gap-3 text-[11px] text-[var(--color-ink-4)]">
            <span>{t('common.total')}: <span className="font-semibold text-[var(--color-ink-2)]">{fmtNumber(lang, totalCount)}</span> {t('traffic.requests')}</span>
            <span className="text-[var(--color-ink-3)]">{fmtBytes(totalBytes, lang)}</span>
          </div>
        )}
      </div>

      {width > 0 && (
        <svg
          width={width}
          height={height}
          viewBox={`0 0 ${width} ${height}`}
          role="img"
          aria-label={label}
          className="overflow-visible"
          onMouseLeave={() => setHovered(null)}
          onTouchEnd={() => setHovered(null)}
        >
          <defs>
            <linearGradient id="kairoBar" x1="0%" y1="0%" x2="0%" y2="100%">
              <stop offset="0%" stopColor="var(--color-brand)" stopOpacity="1" />
              <stop offset="100%" stopColor="var(--color-brand)" stopOpacity="0.55" />
            </linearGradient>
            <linearGradient id="kairoBarHover" x1="0%" y1="0%" x2="0%" y2="100%">
              <stop offset="0%" stopColor="var(--color-brand-hover)" stopOpacity="1" />
              <stop offset="100%" stopColor="var(--color-brand)" stopOpacity="0.9" />
            </linearGradient>
          </defs>

          {/* Horizontal grid lines + y-axis labels */}
          {yTicks.map(({ r, value }) => {
            const y = baselineY - r * plot.plotH
            return (
              <g key={r}>
                <line
                  x1={plot.padLeft}
                  x2={width - 8}
                  y1={y}
                  y2={y}
                  stroke="var(--color-border)"
                  strokeDasharray={r === 0 ? undefined : '3 3'}
                  strokeWidth={1}
                />
                <text
                  x={plot.padLeft - 8}
                  y={y + 3}
                  textAnchor="end"
                  fontSize={10}
                  fill="var(--color-ink-4)"
                  className="mono"
                >
                  {compactNumber(value)}
                </text>
              </g>
            )
          })}

          {buckets.map((b, i) => {
            const h = b.count > 0 ? Math.max(3, Math.round((b.count / max) * plot.plotH)) : 0
            const x = plot.padLeft + i * plot.slot + (plot.slot - plot.barW) / 2
            const isHovered = hovered === i
            const showLabel = i % plot.labelEvery === 0 || i === buckets.length - 1
            return (
              <g
                key={b.bucket}
                onMouseEnter={() => setHovered(i)}
                onTouchStart={() => setHovered(i)}
                className="cursor-pointer"
              >
                <title>{`${bucketTitle(b.bucket)} — ${b.count} ${t('traffic.requests')} · ${fmtBytes(b.total_bytes ?? 0, lang)}`}</title>
                {/* Full-slot hit area */}
                <rect
                  x={plot.padLeft + i * plot.slot}
                  y={topY}
                  width={plot.slot}
                  height={plot.plotH}
                  fill="transparent"
                />
                {h > 0 && (
                  <rect
                    x={x}
                    y={baselineY - h}
                    width={plot.barW}
                    height={h}
                    rx={Math.min(3, plot.barW / 2)}
                    fill={isHovered ? 'url(#kairoBarHover)' : 'url(#kairoBar)'}
                    opacity={hovered === null ? (b.count === max ? 1 : 0.72) : isHovered ? 1 : 0.3}
                  />
                )}
                {showLabel && (
                  <text
                    x={plot.padLeft + i * plot.slot + plot.slot / 2}
                    y={height - 7}
                    textAnchor="middle"
                    fontSize={10}
                    fill="var(--color-ink-4)"
                    className="mono"
                  >
                    {bucketLabel(b.bucket)}
                  </text>
                )}
              </g>
            )
          })}

          <line
            x1={plot.padLeft}
            x2={width - 8}
            y1={baselineY}
            y2={baselineY}
            stroke="var(--color-border-strong)"
            strokeWidth={1}
          />
        </svg>
      )}

      {/* Accessible fallback table for screen readers */}
      <table className="sr-only">
        <caption>{t('traffic.connectionsChart')}</caption>
        <thead>
          <tr><th>{t('traffic.timeCol')}</th><th>{t('traffic.requests')}</th></tr>
        </thead>
        <tbody>
          {buckets.map((b) => (
            <tr key={b.bucket}>
              <td>{fmtDateTime(lang, b.bucket)}</td>
              <td>{b.count}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
