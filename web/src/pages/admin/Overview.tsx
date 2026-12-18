import { useState, useEffect, useMemo } from 'react'
import { Link } from 'react-router-dom'
import { api, type UserData, type ConnectionLogData, type NameCount } from '../../api'
import { useToast } from '../../components/ui/Toast'
import { PageHeader } from '../../components/ui/PageHeader'
import { StatCard } from '../../components/ui/StatCard'
import { Section } from '../../components/ui/Section'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { useI18n } from '../../lib/i18n'
import { fmtBytes, fmtDateTime, fmtNumber, fmtUptime } from '../../lib/fmt'
import { FiUsers, FiActivity, FiRefreshCw, FiServer, FiHardDrive, FiClock } from 'react-icons/fi'

interface HealthData {
  ok?: boolean
  version?: string
  uptime?: string
  uptime_seconds?: number
  host?: string
  vps_ip?: string
  vps_ipv6?: string
  checks?: { database?: { ok?: boolean; error?: string }; allowlisted?: number; restricted?: number; direct?: number }
}

export default function Overview() {
  const [users, setUsers] = useState<UserData[]>([])
  const [recent, setRecent] = useState<ConnectionLogData[]>([])
  const [topDomains, setTopDomains] = useState<NameCount[]>([])
  const [connections, setConnections] = useState(0)
  const [totalBytes, setTotalBytes] = useState(0)
  const [uniqueIPs, setUniqueIPs] = useState(0)
  const [health, setHealth] = useState<HealthData>({})
  const [loading, setLoading] = useState(true)
  const [refreshing, setRefreshing] = useState(false)
  const { error } = useToast()
  const { t, lang } = useI18n()

  const load = async (showSpinner = true) => {
    if (showSpinner) setLoading(true)
    else setRefreshing(true)
    try {
      const [u, tr] = await Promise.all([api.listUsers(), api.traffic('24h')])
      if (u.ok && u.users) setUsers(u.users)
      else if (!u.ok) error(u.error || 'Failed to load users')
      if (tr.ok) {
        setRecent(tr.recent ?? [])
        setTopDomains(tr.top_domains ?? [])
        setConnections(tr.connections ?? 0)
        setTotalBytes(tr.total_bytes ?? 0)
        setUniqueIPs(tr.unique_ips ?? 0)
      }
      setHealth(await api.health())
    } catch (e) {
      error(e instanceof Error ? e.message : 'Failed to load overview')
    } finally {
      setLoading(false)
      setRefreshing(false)
    }
  }

  useEffect(() => {
    load()
    const id = setInterval(() => load(false), 30000)
    return () => clearInterval(id)
  }, [])

  const admins = useMemo(() => users.filter((u) => u.role === 'admin').length, [users])
  const dbOk = health.checks?.database?.ok !== false

  const recentCols: Column<ConnectionLogData>[] = [
    { key: 'ip', header: 'IP', className: 'mono text-xs', cell: (l) => l.ip },
    { key: 'user', header: t('traffic.userCol'), cell: (l) => <span className="badge">{l.username || '—'}</span> },
    { key: 'domain', header: t('traffic.domainCol'), className: 'mono text-xs break-all', cell: (l) => l.domain },
    { key: 'bytes', header: t('traffic.bandwidth'), className: 'mono text-xs', cell: (l) => fmtBytes(l.total_bytes ?? 0, lang) },
    { key: 'time', header: t('traffic.timeCol'), className: 'whitespace-nowrap text-xs text-[var(--color-ink-3)]', cell: (l) => fmtDateTime(lang, l.created_at) },
  ]

  const userCols: Column<UserData>[] = [
    { key: 'username', header: 'User', className: 'font-medium', cell: (u) => u.username },
    { key: 'role', header: 'Role', cell: (u) => <span className="badge">{u.role}</span> },
    { key: 'used', header: t('users.dataUsed'), className: 'mono text-xs', cell: (u) => fmtBytes(u.bytes_used ?? 0, lang) },
    { key: 'login', header: 'Last login', className: 'text-xs text-[var(--color-ink-3)]', cell: (u) => (u.last_login ? fmtDateTime(lang, u.last_login) : '—') },
  ]

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('overview.title')}
        subtitle={t('overview.subtitle')}
        actions={
          <button onClick={() => load(false)} disabled={refreshing} className="btn btn-outline btn-sm inline-flex items-center gap-1.5">
            <FiRefreshCw size={12} className={refreshing ? 'animate-spin' : ''} /> {refreshing ? t('common.refreshing') : t('common.refresh')}
          </button>
        }
      />

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          label={t('overview.totalUsers')}
          value={loading ? '…' : fmtNumber(lang, users.length)}
          hint={`${admins} admin · ${users.length - admins} user`}
          icon={<FiUsers size={16} />}
          to="/admin/users"
        />
        <StatCard
          label={`${t('traffic.requests')} (24h)`}
          value={loading ? '…' : fmtNumber(lang, connections)}
          hint={`${fmtNumber(lang, uniqueIPs)} ${t('traffic.uniqueIps')}`}
          icon={<FiActivity size={16} />}
          tone="brand"
          to="/traffic"
        />
        <StatCard
          label={t('overview.bandwidth24h')}
          value={loading ? '…' : fmtBytes(totalBytes, lang)}
          hint={topDomains.slice(0, 2).map((d) => d.name).join(', ') || undefined}
          icon={<FiHardDrive size={16} />}
          tone="emerald"
          to="/traffic"
        />
        <StatCard
          label={t('overview.health')}
          value={dbOk ? t('overview.online') : t('overview.degraded')}
          hint={`${health.version || '–'} · ${fmtUptime(lang, health.uptime_seconds)}`}
          icon={<FiServer size={16} />}
          tone={dbOk ? 'emerald' : 'rose'}
          action={<a href="/healthz?detailed=1" target="_blank" rel="noreferrer" className="text-[var(--color-brand)] hover:underline">{t('common.details')} →</a>}
        />
      </div>

      <Section title={t('overview.systemInfo')} description={`${health.host || '—'}${health.vps_ip ? ` · ${health.vps_ip}` : ''}${health.vps_ipv6 ? ` · ${health.vps_ipv6}` : ''}`}>
        <div className="grid gap-3 sm:grid-cols-3">
          <div className="flex items-center justify-between rounded-lg border border-[var(--color-border)] px-4 py-3">
            <span className="text-xs text-[var(--color-ink-3)]">{t('traffic.uptime')}</span>
            <span className="mono inline-flex items-center gap-1.5 text-xs font-semibold"><FiClock size={12} /> {fmtUptime(lang, health.uptime_seconds)}</span>
          </div>
          <div className="flex items-center justify-between rounded-lg border border-[var(--color-border)] px-4 py-3">
            <span className="text-xs text-[var(--color-ink-3)]">{t('overview.allowlistedRestricted')}</span>
            <span className="mono text-xs font-semibold">{fmtNumber(lang, health.checks?.allowlisted ?? 0)} / {fmtNumber(lang, health.checks?.restricted ?? 0)}</span>
          </div>
          <div className="flex items-center justify-between rounded-lg border border-[var(--color-border)] px-4 py-3">
            <span className="text-xs text-[var(--color-ink-3)]">{t('common.version')}</span>
            <span className="mono text-xs font-semibold">{health.version || '–'}</span>
          </div>
        </div>
      </Section>

      <Section
        title={t('traffic.recent')}
        actions={<Link to="/traffic" className="text-xs font-medium text-[var(--color-brand)] no-underline hover:underline">{t('common.viewAll')} →</Link>}
      >
        <div className="card overflow-hidden">
          <DataTable
            columns={recentCols}
            rows={recent.slice(0, 8)}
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
                    <span className="badge shrink-0">{l.username || '—'}</span>
                    <span className="mono truncate">{l.ip}</span>
                  </span>
                  <span className="shrink-0 text-[var(--color-ink-4)]">{fmtDateTime(lang, l.created_at)}</span>
                </div>
              </div>
            )}
          />
        </div>
      </Section>

      <Section
        title={t('overview.users')}
        actions={<Link to="/admin/users" className="text-xs font-medium text-[var(--color-brand)] no-underline hover:underline">{t('common.manage')} →</Link>}
      >
        <div className="card overflow-hidden">
          <DataTable
            columns={userCols}
            rows={users.slice(0, 8)}
            rowKey={(u) => u.id}
            emptyTitle={t('overview.noUsers')}
            mobileRow={(u) => (
              <div className="flex items-center justify-between gap-3">
                <div className="flex min-w-0 items-center gap-2">
                  <span className="grid h-7 w-7 shrink-0 place-items-center rounded-full border bg-[var(--color-raised)] text-[11px] font-bold">
                    {u.username[0]?.toUpperCase()}
                  </span>
                  <span className="truncate text-sm font-medium">{u.username}</span>
                  <span className="badge shrink-0">{u.role}</span>
                </div>
                <div className="shrink-0 text-end">
                  <div className="mono text-[11px] font-semibold">{fmtBytes(u.bytes_used ?? 0, lang)}</div>
                  <div className="text-[10px] text-[var(--color-ink-4)]">{u.last_login ? fmtDateTime(lang, u.last_login) : '—'}</div>
                </div>
              </div>
            )}
          />
        </div>
      </Section>
    </div>
  )
}
