import { useState, useEffect } from 'react'
import { api, type UsageResponse } from '../api'
import { useToast } from './ui/Toast'
import { Modal } from './ui/Modal'
import { useI18n } from '../lib/i18n'
import { fmtBytes } from '../lib/fmt'
import { FiMapPin, FiPlus, FiTrash2, FiRefreshCw, FiInfo } from 'react-icons/fi'

// MyIPsCard is the self-service allowlist manager: add/remove the IPs (or CIDR
// ranges for admins) allowed to be split-routed for this account.
export default function MyIPsCard({ onChange }: { onChange?: () => void }) {
  const [ips, setIps] = useState<{ id: number; ip: string; is_cidr?: boolean; created_at: string }[]>([])
  const [limit, setLimit] = useState<number>(3)
  const [currentIp, setCurrentIp] = useState<string | null>(null)
  const [covered, setCovered] = useState(false)
  const [coveredBy, setCoveredBy] = useState<string | null>(null)
  const [atLimit, setAtLimit] = useState(false)
  const [ipInput, setIpInput] = useState('')
  const [adding, setAdding] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null)
  const [deleting, setDeleting] = useState(false)
  const { success, error } = useToast()
  const { t } = useI18n()

  const load = async () => {
    const r = await api.myIPs()
    if (r.ok) {
      setIps(r.ips ?? [])
      setLimit(r.limit ?? 3)
      setCurrentIp(r.client_ip ?? null)
      setCovered(!!r.client_ip_covered)
      setCoveredBy(r.client_ip_covered_by ?? null)
      setAtLimit(!!r.at_limit)
      onChange?.()
    } else {
      error(r.error ?? t('common.error'))
    }
    if (!r.client_ip) {
      const ip = await api.myIP()
      setCurrentIp(ip.ip)
    }
  }
  useEffect(() => { load() }, [])

  const add = async (target?: string) => {
    const value = (target ?? ipInput).trim()
    if (!value) return
    setAdding(true)
    const r = await api.addMyIP(value)
    if (r.ok) {
      success(t('ips.addedSuccess'))
      setIpInput('')
      load()
    } else error(r.error ?? t('common.error'))
    setAdding(false)
  }

  const remove = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    const r = await api.removeMyIP(deleteTarget)
    if (r.ok) {
      success(t('ips.removedSuccess'))
      setDeleteTarget(null)
      load()
    } else {
      error(r.error ?? t('common.error'))
      setDeleteTarget(null)
    }
    setDeleting(false)
  }

  const unlimited = limit === 0
  const hasCurrent = !!currentIp && ips.some((i) => i.ip === currentIp)

  return (
    <section className="card space-y-4 p-4 sm:p-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div>
          <h3 className="flex items-center gap-2 text-sm font-semibold"><FiMapPin size={14} /> {t('ips.title')}</h3>
          <p className="mt-1 text-xs text-[var(--color-ink-3)]">{t('ips.subtitle')}</p>
        </div>
        <button onClick={load} className="btn btn-ghost btn-sm inline-flex items-center gap-1"><FiRefreshCw size={12} /> {t('common.refresh')}</button>
      </div>

      {currentIp && (
        <div className={`flex flex-wrap items-center gap-3 rounded-lg border p-3 text-xs ${covered ? 'border-[var(--color-emerald)]/30 bg-[var(--color-emerald-soft)]' : 'border-[var(--color-border)] bg-[var(--color-raised)]'}`}>
          <div className="min-w-0 flex-1">
            <div className="text-[11px] text-[var(--color-ink-4)]">{t('ips.currentDetected')}</div>
            <div className="mono mt-0.5 text-sm font-semibold">{currentIp}</div>
            <div className="mt-1 text-[11px] text-[var(--color-ink-3)]">
              {covered
                ? (coveredBy && coveredBy !== currentIp ? t('ips.clientDetectedCidr', { cidr: coveredBy }) : t('ips.active'))
                : t('ips.notAddedDesc')}
            </div>
          </div>
          {!hasCurrent && !covered && (
            <button onClick={() => add(currentIp)} disabled={adding || atLimit} className="btn btn-primary btn-sm shrink-0">
              {t('ips.addCurrentNow')}
            </button>
          )}
        </div>
      )}

      <div className="flex gap-2">
        <div className="field-wrap flex-1">
          <span className="field-icon"><FiMapPin size={14} /></span>
          <input
            value={ipInput}
            onChange={(e) => setIpInput(e.target.value)}
            onKeyDown={(e) => { if (e.key === 'Enter') add() }}
            placeholder="1.2.3.4 or 10.0.0.0/24"
            className="input input-with-icon ltr"
          />
        </div>
        <button onClick={() => add()} disabled={adding || !ipInput.trim() || atLimit} className="btn btn-primary inline-flex items-center gap-1">
          <FiPlus size={12} /> {adding ? t('common.loading') : t('ips.add')}
        </button>
      </div>

      <div className="flex items-center justify-between text-[11px] text-[var(--color-ink-4)]">
        <span>{t('ips.usage', { used: ips.length, limit: unlimited ? '∞' : limit })}</span>
        {atLimit && <span className="text-[var(--color-amber)]">{t('ips.atLimitDesc')}</span>}
      </div>

      {ips.length === 0 ? (
        <p className="rounded-lg border border-dashed border-[var(--color-border)] px-4 py-6 text-center text-xs text-[var(--color-ink-3)]">{t('ips.empty')}</p>
      ) : (
        <div className="divide-y divide-[var(--color-border)] rounded-lg border border-[var(--color-border)]">
          {ips.map((item) => {
            const isCidr = item.is_cidr || item.ip.includes('/')
            return (
              <div key={item.id} className="flex items-center gap-3 px-3 py-2.5">
                <span className="mono flex-1 truncate text-sm">{item.ip}</span>
                {isCidr && <span className="badge bg-[var(--color-violet-soft)] text-[var(--color-violet)]">CIDR</span>}
                <button onClick={() => setDeleteTarget(item.ip)} className="btn btn-ghost btn-sm text-[var(--color-rose)]" aria-label={`Remove ${item.ip}`}>
                  <FiTrash2 size={13} />
                </button>
              </div>
            )
          })}
        </div>
      )}

      <Modal open={!!deleteTarget} onClose={() => !deleting && setDeleteTarget(null)} title={t('ips.deleteTitle')} description={t('ips.deleteBody', { ip: deleteTarget ?? '' })}>
        <div className="mt-5 flex justify-end gap-2">
          <button onClick={() => setDeleteTarget(null)} disabled={deleting} className="btn btn-ghost text-xs">{t('common.cancel')}</button>
          <button onClick={remove} disabled={deleting} className="btn btn-danger text-xs font-semibold inline-flex items-center gap-1">
            <FiTrash2 size={12} /> {deleting ? t('common.loading') : t('common.delete')}
          </button>
        </div>
      </Modal>
    </section>
  )
}

export function UsageCard() {
  const [usage, setUsage] = useState<UsageResponse | null>(null)
  const { t, lang } = useI18n()

  useEffect(() => { api.myUsage().then((r) => { if (r.ok) setUsage(r) }) }, [])
  const data = usage?.data
  const ips = usage?.ips
  const usedPct = data && data.limit > 0 ? Math.min(100, Math.round((data.used / data.limit) * 100)) : 0
  return (
    <div className="card space-y-4 p-4 sm:p-5">
      <h3 className="flex items-center gap-2 text-sm font-semibold"><FiInfo size={14} /> {t('dashboard.account')}</h3>
      <div className="grid gap-3 sm:grid-cols-3">
        <div>
          <div className="text-[11px] text-[var(--color-ink-4)]">{t('traffic.dataUsage')}</div>
          <div className="mono mt-1 text-sm font-semibold">{fmtBytes(data?.used ?? 0, lang)}</div>
          <div className="text-[11px] text-[var(--color-ink-3)]">
            {data?.unlimited ? t('users.unlimited') : `/ ${fmtBytes(data?.limit ?? 0, lang)}`}
          </div>
          {data && !data.unlimited && (
            <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-[var(--color-raised)]">
              <div className="h-full rounded-full bg-[var(--color-brand)]" style={{ width: `${usedPct}%` }} />
            </div>
          )}
        </div>
        <div>
          <div className="text-[11px] text-[var(--color-ink-4)]">{t('ips.typeSingle')}</div>
          <div className="mono mt-1 text-sm font-semibold">{ips?.used ?? 0} / {ips?.unlimited ? '∞' : ips?.limit ?? 0}</div>
        </div>
        <div>
          <div className="text-[11px] text-[var(--color-ink-4)]">{t('users.rateLimit')}</div>
          <div className="mono mt-1 text-sm font-semibold">{usage?.requests?.unlimited ? t('users.unlimited') : `${usage?.requests?.rate_limit ?? 0}/s`}</div>
        </div>
      </div>
    </div>
  )
}
