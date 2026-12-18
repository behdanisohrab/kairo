import { useState, useEffect } from 'react'
import { api, type AdminTrafficResponse, type UserTrafficResponse, type NameCount, type UserTrafficStats, type IPTrafficStats, type TrafficBucket as MetricBucket } from '../api'
import { useAuth } from '../App'
import { useI18n } from '../lib/i18n'
import { PageHeader } from '../components/ui/PageHeader'
import { StatCard } from '../components/ui/StatCard'
import { Section } from '../components/ui/Section'
import { DataTable, type Column } from '../components/ui/DataTable'
import BarChart from '../components/charts/BarChart'
import { fmtBytes, fmtDateTime, fmtNumber, fmtUptime } from '../lib/fmt'
import { FiActivity, FiClock, FiUsers, FiGlobe, FiRefreshCw, FiHardDrive } from 'react-icons/fi'


// Reshape sparse API buckets into a complete, evenly-spaced series for the
// selected range: hourly for 24h, daily for 7d/30d. Missing slots stay at zero
// so the chart has a stable time axis instead of collapsing around gaps.
function buildChartBuckets(
  buckets: MetricBucket[],
  range: string,
): MetricBucket[] {
  if (range === '24h') {
    const now = new Date()
    const end = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate(), now.getUTCHours()))
    const slots = new Map<string, MetricBucket>()
    for (let i = 23; i >= 0; i--) {
      const d = new Date(end.getTime() - i * 3600_000)
      const key = `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}-${String(d.getUTCDate()).padStart(2, '0')}T${String(d.getUTCHours()).padStart(2, '0')}:00:00Z`
      slots.set(key, { bucket: key, count: 0, bytes_sent: 0, bytes_received: 0, total_bytes: 0 })
    }
    for (const b of buckets) {
      const entry = slots.get(b.bucket)
      if (!entry) continue
      entry.count += b.count
      entry.bytes_sent = (entry.bytes_sent ?? 0) + (b.bytes_sent ?? 0)
      entry.bytes_received = (entry.bytes_received ?? 0) + (b.bytes_received ?? 0)
      entry.total_bytes = (entry.total_bytes ?? 0) + (b.total_bytes ?? 0)
    }
    return Array.from(slots.values())
  }
  const days = range === '7d' ? 7 : 30
  const now = new Date()
  const end = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate()))
  const slots = new Map<string, MetricBucket>()
  for (let i = days - 1; i >= 0; i--) {
    const d = new Date(end.getTime() - i * 86400_000)
    const key = `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, '0')}-${String(d.getUTCDate()).padStart(2, '0')}`
    slots.set(key, { bucket: key, count: 0, bytes_sent: 0, bytes_received: 0, total_bytes: 0 })
  }
  for (const b of buckets) {
    const key = b.bucket.slice(0, 10)
    const entry = slots.get(key)
    if (!entry) continue
    entry.count += b.count
    entry.bytes_sent = (entry.bytes_sent ?? 0) + (b.bytes_sent ?? 0)
    entry.bytes_received = (entry.bytes_received ?? 0) + (b.bytes_received ?? 0)
    entry.total_bytes = (entry.total_bytes ?? 0) + (b.total_bytes ?? 0)
  }
  return Array.from(slots.values())
}

function TopTable({ title, rows }: { title: string; rows: NameCount[] }) {
  const { t, lang } = useI18n()
  const columns: Column<NameCount>[] = [
    { key: 'name', header: t('traffic.domainCol'), className: 'mono text-xs break-all', cell: (r) => r.name },
    { key: 'count', header: t('traffic.countCol'), className: 'mono text-xs text-end', cell: (r) => fmtNumber(lang, r.count) },
    { key: 'bytes', header: t('traffic.bandwidthCol'), className: 'mono text-xs text-end', cell: (r) => fmtBytes(r.total_bytes ?? 0, lang) },
  ]
  return (
    <div className="card overflow-hidden">
      <h3 className="border-b border-[var(--color-border)] px-4 py-3 text-sm font-semibold">{title}</h3>
      <DataTable
        columns={columns}
        rows={rows}
        rowKey={(r) => r.name}
        emptyTitle={t('traffic.noData')}
        mobileRow={(r) => (
          <div className="flex items-center justify-between gap-3">
            <span className="mono min-w-0 truncate text-xs font-medium">{r.name}</span>
            <span className="shrink-0 text-end text-[11px]">
              <span className="mono font-semibold">{fmtBytes(r.total_bytes ?? 0, lang)}</span>
              <span className="ms-2 text-[var(--color-ink-4)]">{fmtNumber(lang, r.count)}</span>
            </span>
          </div>
        )}
      />
    </div>
  )
}

export default function Traffic() {
  const { user } = useAuth()
  const { t, lang } = useI18n()
  const [range, setRange] = useState('24h')
  const [admin, setAdmin] = useState<AdminTrafficResponse | null>(null)
  const [mine, setMine] = useState<UserTrafficResponse | null>(null)
  const [loading, setLoading] = useState(true)

  const load = async () => {
    setLoading(true)
    if (user?.role === 'admin') {
      const r = await api.traffic(range)
      setAdmin(r.ok ? r : null)
    } else {
      const r = await api.myTraffic(range)
      setMine(r.ok ? r : null)
    }
    setLoading(false)
  }
  useEffect(() => { load() }, [user?.role, range])

  const isAdmin = user?.role === 'admin'
  const totalBytes = (isAdmin ? admin?.total_bytes : mine?.total_bytes) ?? 0
  const sent = (isAdmin ? admin?.bytes_sent : mine?.bytes_sent) ?? 0
  const received = (isAdmin ? admin?.bytes_received : mine?.bytes_received) ?? 0

  const recentColumns: Column<import('../api').ConnectionLogData>[] = [
    { key: 'ip', header: 'IP', className: 'mono text-xs', cell: (l) => l.ip },
    { key: 'user', header: t('traffic.userCol'), className: 'text-xs', cell: (l) => l.username || '—' },
    { key: 'domain', header: t('traffic.domainCol'), className: 'mono text-xs break-all', cell: (l) => l.domain },
    { key: 'bytes', header: t('traffic.bandwidthCol'), className: 'mono text-xs', cell: (l) => fmtBytes(l.total_bytes ?? 0, lang) },
    { key: 'time', header: t('traffic.timeCol'), className: 'whitespace-nowrap text-xs text-[var(--color-ink-3)]', cell: (l) => fmtDateTime(lang, l.created_at) },
  ]

  const topUsers = admin?.top_users ?? []
  const topIPs = (isAdmin ? admin?.top_ips : mine?.top_ips) ?? []

  const userColumns: Column<UserTrafficStats>[] = [
    { key: 'username', header: t('traffic.userCol'), className: 'text-xs font-medium', cell: (r) => r.username },
    { key: 'connections', header: t('traffic.countCol'), className: 'mono text-xs text-end', cell: (r) => fmtNumber(lang, r.connections) },
    { key: 'bytes', header: t('traffic.bandwidthCol'), className: 'mono text-xs text-end', cell: (r) => fmtBytes(r.total_bytes, lang) },
  ]
  const ipColumns: Column<IPTrafficStats>[] = [
    { key: 'ip', header: 'IP', className: 'mono text-xs', cell: (r) => r.ip },
    { key: 'user', header: t('traffic.userCol'), className: 'text-xs', cell: (r) => r.username || '—' },
    { key: 'connections', header: t('traffic.countCol'), className: 'mono text-xs text-end', cell: (r) => fmtNumber(lang, r.connections) },
    { key: 'bytes', header: t('traffic.bandwidthCol'), className: 'mono text-xs text-end', cell: (r) => fmtBytes(r.total_bytes, lang) },
  ]

  return (
    <div className="space-y-5">
      <PageHeader
        title={t('traffic.title')}
        icon={<FiActivity size={20} />}
        subtitle={isAdmin ? t('traffic.subtitleAdmin') : t('traffic.subtitleUser')}
        actions={
          <>
            {['24h', '7d', '30d'].map((r) => (
              <button key={r} onClick={() => setRange(r)} className={`btn btn-sm ${range === r ? 'btn-primary' : 'btn-outline'}`}>
                {t(`traffic.range${r.charAt(0).toUpperCase()}${r.slice(1)}` as Parameters<typeof t>[0])}
              </button>
            ))}
            <button onClick={load} className="btn btn-outline btn-sm inline-flex items-center gap-1"><FiRefreshCw size={12} /> {t('common.refresh')}</button>
          </>
        }
      />

      {loading ? (
        <div className="space-y-4">
          <div className="grid gap-3 sm:grid-cols-4">{[0, 1, 2, 3].map((i) => <div key={i} className="skeleton h-24 rounded-xl" />)}</div>
          <div className="skeleton h-48 rounded-xl" />
        </div>
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <StatCard
              label={t('traffic.requests')}
              value={fmtNumber(lang, (isAdmin ? admin?.connections : mine?.total_requests) ?? 0)}
              icon={<FiActivity size={16} />}
              tone="brand"
            />
            <StatCard
              label={t('traffic.bandwidth')}
              value={fmtBytes(totalBytes, lang)}
              hint={`${t('traffic.upload')} ${fmtBytes(sent, lang)} · ${t('traffic.download')} ${fmtBytes(received, lang)}`}
              icon={<FiHardDrive size={16} />}
              tone="emerald"
            />
            {isAdmin ? (
              <>
                <StatCard label={t('traffic.uniqueIps')} value={fmtNumber(lang, admin?.unique_ips ?? 0)} icon={<FiUsers size={16} />} />
                <StatCard label={t('traffic.uptime')} value={fmtUptime(lang, admin?.uptime_seconds)} icon={<FiClock size={16} />} />
              </>
            ) : (
              <StatCard label={t('traffic.uniqueDomains')} value={fmtNumber(lang, mine?.unique_domains ?? 0)} icon={<FiGlobe size={16} />} />
            )}
          </div>

          <Section title={t('traffic.connectionsChart')}>
            <div className="card p-4 sm:p-5">
              <BarChart
                buckets={buildChartBuckets((isAdmin ? admin?.buckets : mine?.buckets) ?? [], range)}
                label={t('traffic.noData')}
              />
            </div>
          </Section>

          {isAdmin && (
            <div className="grid gap-4 lg:grid-cols-2">
              <TopTable title={t('traffic.topDomains')} rows={admin?.top_domains ?? []} />
              <div className="card overflow-hidden">
                <h3 className="border-b border-[var(--color-border)] px-4 py-3 text-sm font-semibold">{t('traffic.perUser')}</h3>
                <DataTable
                  columns={userColumns}
                  rows={topUsers}
                  rowKey={(r) => r.username}
                  emptyTitle={t('traffic.noData')}
                  mobileRow={(r) => (
                    <div className="flex items-center justify-between gap-3">
                      <span className="truncate text-xs font-medium">{r.username}</span>
                      <span className="shrink-0 text-end text-[11px]">
                        <span className="mono font-semibold">{fmtBytes(r.total_bytes, lang)}</span>
                        <span className="ms-2 text-[var(--color-ink-4)]">{fmtNumber(lang, r.connections)}</span>
                      </span>
                    </div>
                  )}
                />
              </div>
            </div>
          )}

          {topIPs.length > 0 && (
            <div className="card overflow-hidden">
              <h3 className="border-b border-[var(--color-border)] px-4 py-3 text-sm font-semibold">{t('traffic.perIP')}</h3>
              <DataTable
                columns={ipColumns}
                rows={topIPs}
                rowKey={(r) => r.ip}
                emptyTitle={t('traffic.noData')}
                mobileRow={(r) => (
                  <div className="space-y-1">
                    <div className="flex items-center justify-between gap-2">
                      <span className="mono min-w-0 truncate text-xs font-semibold">{r.ip}</span>
                      <span className="mono shrink-0 text-xs font-semibold">{fmtBytes(r.total_bytes, lang)}</span>
                    </div>
                    <div className="flex items-center justify-between gap-2 text-[11px] text-[var(--color-ink-3)]">
                      <span>{r.username || '—'}</span>
                      <span>{fmtNumber(lang, r.connections)} {t('traffic.requests')}</span>
                    </div>
                  </div>
                )}
              />
            </div>
          )}

          <Section title={t('traffic.recent')}>
            <div className="card overflow-hidden">
              <DataTable
                columns={recentColumns}
                rows={(isAdmin ? admin?.recent : mine?.recent) ?? []}
                rowKey={(l) => l.id}
                emptyTitle={t('traffic.noRecent')}
                mobileRow={(l) => (
                  <div className="space-y-1.5">
                    <div className="flex items-center justify-between gap-2">
                      <span className="mono min-w-0 truncate text-xs font-semibold">{l.domain}</span>
                      <span className="mono shrink-0 text-xs font-semibold">{fmtBytes(l.total_bytes ?? 0, lang)}</span>
                    </div>
                    <div className="flex items-center justify-between gap-2 text-[11px] text-[var(--color-ink-3)]">
                      <span className="flex min-w-0 items-center gap-1.5">
                        {isAdmin && <span className="badge shrink-0">{l.username || '—'}</span>}
                        <span className="mono truncate">{l.ip}</span>
                      </span>
                      <span className="shrink-0 text-[var(--color-ink-4)]">{fmtDateTime(lang, l.created_at)}</span>
                    </div>
                  </div>
                )}
              />
            </div>
          </Section>
        </>
      )}
    </div>
  )
}
