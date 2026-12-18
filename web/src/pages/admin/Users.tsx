import { useState, useEffect, useMemo } from 'react'
import { Link } from 'react-router-dom'
import { api, type UserData } from '../../api'
import { useToast } from '../../components/ui/Toast'
import { ConfirmModal, Modal } from '../../components/ui/Modal'
import { PageHeader } from '../../components/ui/PageHeader'
import { DataTable, type Column } from '../../components/ui/DataTable'
import EditUserModal from '../../components/admin/EditUserModal'
import { useI18n } from '../../lib/i18n'
import { fmtBytes, fmtNumber } from '../../lib/fmt'
import {
  FiSearch, FiPlus, FiTrash2, FiKey, FiCopy, FiCheck, FiX,
  FiUserPlus, FiZap, FiEdit3, FiShield, FiExternalLink, FiUsers,
} from 'react-icons/fi'

function validateUsername(v: string) {
  if (v.length < 3) return 'At least 3 characters'
  if (!/^[a-zA-Z0-9._-]+$/.test(v)) return 'Only letters, numbers, dot, dash, underscore'
  return null
}
function validatePassword(v: string) {
  if (v.length < 6) return 'At least 6 characters'
  return null
}

export default function Users() {
  const [users, setUsers] = useState<UserData[]>([])
  const [loading, setLoading] = useState(true)
  const [query, setQuery] = useState('')
  const [fromDate, setFromDate] = useState('')
  const [toDate, setToDate] = useState('')
  const [showCreate, setShowCreate] = useState(false)
  const [formUser, setFormUser] = useState('')
  const [formPass, setFormPass] = useState('')
  const [formRate, setFormRate] = useState('100')
  const [unlimited, setUnlimited] = useState(false)
  const [formIpLimit, setFormIpLimit] = useState('5')
  const [unlimitedIp, setUnlimitedIp] = useState(false)
  const [formDataGb, setFormDataGb] = useState('')
  const [unlimitedData, setUnlimitedData] = useState(true)
  const [creating, setCreating] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<UserData | null>(null)
  const [regenTarget, setRegenTarget] = useState<UserData | null>(null)
  const [regenLoading, setRegenLoading] = useState(false)
  const [editTarget, setEditTarget] = useState<UserData | null>(null)
  const [lastKey, setLastKey] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const [ipCounts, setIpCounts] = useState<Record<number, number>>({})
  const { success, error } = useToast()
  const { t, lang } = useI18n()

  const load = async () => {
    setLoading(true)
    const params = fromDate || toDate ? { from: fromDate || undefined, to: toDate || undefined } : undefined
    const r = await api.listUsers(params)
    if (r.ok && r.users) {
      setUsers(r.users)
      Promise.all(r.users.map(async (u) => {
        const ir = await api.userIPs(u.id)
        return [u.id, ir.ok ? (ir.ips?.length ?? 0) : 0] as const
      })).then((pairs) => {
        const m: Record<number, number> = {}
        for (const [id, c] of pairs) m[id] = c
        setIpCounts(m)
      })
    } else if (!r.ok) error(r.error || 'Failed to load users')
    setLoading(false)
  }
  useEffect(() => { load() }, [])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return users
    return users.filter((u) => u.username.toLowerCase().includes(q) || u.role.toLowerCase().includes(q))
  }, [users, query])

  const create = async (e: React.FormEvent) => {
    e.preventDefault()
    const uErr = validateUsername(formUser.trim())
    const pErr = validatePassword(formPass)
    if (uErr || pErr) { error(uErr || pErr || 'Fix form errors'); return }
    setCreating(true)
    const rate = unlimited ? 0 : (parseInt(formRate) || 100)
    const ipLim = unlimitedIp ? 0 : (parseInt(formIpLimit) || 5)
    const dataLim = unlimitedData ? 0 : Math.round((parseFloat(formDataGb) || 0) * 1024 ** 3)
    const r = await api.createUser(formUser.trim(), formPass, rate, ipLim, dataLim)
    if (r.ok && r.user) {
      success(`User "${r.user.username}" created`)
      setLastKey(r.user.api_key)
      setFormUser(''); setFormPass(''); setShowCreate(false); setUnlimited(false)
      setFormRate('100'); setUnlimitedIp(false); setFormIpLimit('5')
      setUnlimitedData(true); setFormDataGb('')
      load()
    } else error(r.error || 'Failed to create user')
    setCreating(false)
  }

  const confirmDelete = async () => {
    if (!deleteTarget) return
    const r = await api.deleteUser(deleteTarget.id)
    if (r.ok) { success(`Deleted "${deleteTarget.username}"`); setDeleteTarget(null); load() }
    else error(r.error || 'Failed to delete')
  }
  const confirmRegen = async () => {
    if (!regenTarget) return
    setRegenLoading(true)
    const r = await api.regenerateAPIKey(regenTarget.id)
    if (r.ok && r.api_key) { setLastKey(r.api_key); success(`API key regenerated for "${regenTarget.username}"`); load() }
    else error(r.error || 'Failed to regenerate')
    setRegenLoading(false); setRegenTarget(null)
  }
  const copyKey = async (key: string) => {
    await navigator.clipboard.writeText(key)
    setCopied(true); setTimeout(() => setCopied(false), 1200)
  }

  const columns: Column<UserData>[] = [
    {
      key: 'user',
      header: 'User',
      cell: (u) => (
        <div className="flex items-center gap-2.5">
          <span className="grid h-7 w-7 place-items-center rounded-full border bg-[var(--color-raised)] text-xs font-bold">
            {u.username[0]?.toUpperCase()}
          </span>
          <div className="min-w-0">
            <div className="font-medium">{u.username}</div>
            <div className="mono text-[11px] text-[var(--color-ink-4)]">#{u.id}</div>
          </div>
        </div>
      ),
    },
    {
      key: 'role',
      header: 'Role',
      cell: (u) => (
        <span
          className="badge"
          style={{
            background: u.role === 'admin' ? 'var(--color-ink)' : 'var(--color-raised)',
            color: u.role === 'admin' ? 'var(--color-bg)' : 'var(--color-ink-2)',
            borderColor: u.role === 'admin' ? 'var(--color-ink)' : 'var(--color-border)',
          }}
        >
          {u.role}
        </span>
      ),
    },
    {
      key: 'rate',
      header: t('users.rateLimit'),
      cell: (u) => (
        <span className="text-xs">
          {u.rate_limit === 0 ? (
            <span className="badge bg-[var(--color-violet-soft)] text-[var(--color-violet)]"><FiZap size={10} /> {t('users.unlimited')}</span>
          ) : `${u.rate_limit}/s`}
        </span>
      ),
    },
    {
      key: 'data',
      header: t('users.dataLimit'),
      cell: (u) => (
        <span className="text-xs">
          <span className="mono">{fmtBytes(u.bytes_used ?? 0, lang)}</span>
          <span className="text-[var(--color-ink-4)]"> / {u.data_limit ? fmtBytes(u.data_limit, lang) : t('users.unlimited')}</span>
        </span>
      ),
    },
    {
      key: 'ips',
      header: 'IPs',
      cell: (u) => (
        <span className="inline-flex items-center gap-1 text-xs text-[var(--color-ink-3)]">
          <FiShield size={11} />
          {fmtNumber(lang, ipCounts[u.id] ?? 0)} / {u.ip_limit === 0 ? '∞' : u.ip_limit}
          <Link to="/admin/ips" className="ms-1 inline-flex items-center gap-0.5 text-[var(--color-brand)] no-underline hover:underline">
            <FiExternalLink size={9} />
          </Link>
        </span>
      ),
    },
    {
      key: 'created',
      header: 'Created',
      className: 'hidden lg:table-cell text-xs text-[var(--color-ink-3)]',
      headerClassName: 'hidden lg:table-cell',
      cell: (u) => new Date(u.created_at).toLocaleDateString(),
    },
    {
      key: 'actions',
      header: '',
      headerClassName: 'w-[1%]',
      className: 'whitespace-nowrap text-end',
      cell: (u) => (
        <div className="flex justify-end gap-1.5">
          <button onClick={() => setEditTarget(u)} className="btn btn-outline btn-sm inline-flex items-center gap-1">
            <FiEdit3 size={12} /> {t('users.edit')}
          </button>
          <button onClick={() => setRegenTarget(u)} className="btn btn-ghost btn-sm inline-flex items-center gap-1" title="Regenerate API key">
            <FiKey size={12} />
          </button>
          <button onClick={() => setDeleteTarget(u)} disabled={u.role === 'admin'} className="btn btn-danger btn-sm inline-flex items-center gap-1">
            <FiTrash2 size={12} />
          </button>
        </div>
      ),
    },
  ]

  return (
    <div className="space-y-5">
      <PageHeader
        title={t('users.title')}
        icon={<FiUsers size={20} />}
        subtitle={t('users.subtitle', { filtered: filtered.length, total: users.length })}
        actions={
          <button onClick={() => setShowCreate((v) => !v)} className={`btn ${showCreate ? 'btn-outline' : 'btn-primary'} inline-flex items-center gap-1.5`}>
            {showCreate ? <FiX size={14} /> : <FiPlus size={14} />} {showCreate ? t('users.close') : t('users.newUser')}
          </button>
        }
      />

      {lastKey && (
        <div className="flex flex-wrap items-center gap-3 rounded-xl border border-[var(--color-emerald)]/30 bg-[var(--color-emerald-soft)] px-4 py-3 text-sm">
          <span className="inline-flex items-center gap-1.5 font-semibold text-[var(--color-emerald)]"><FiKey size={14} /> {t('users.apiKey')}</span>
          <code className="inline flex-1 break-all text-xs">{lastKey}</code>
          <button onClick={() => copyKey(lastKey)} className="btn btn-outline btn-sm shrink-0 inline-flex items-center gap-1">
            {copied ? <FiCheck size={12} /> : <FiCopy size={12} />} {copied ? t('common.copied') : t('common.copy')}
          </button>
          <button onClick={() => setLastKey(null)} className="btn btn-ghost btn-sm">{t('users.dismiss')}</button>
        </div>
      )}

      {showCreate && (
        <form onSubmit={create} className="card animate-in space-y-4 p-5" noValidate>
          <div>
            <h3 className="flex items-center gap-1.5 text-sm font-semibold"><FiUserPlus size={14} /> {t('users.createTitle')}</h3>
            <p className="mt-1 text-xs text-[var(--color-ink-3)]">{t('users.createDesc')}</p>
          </div>
          <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
            <div>
              <label htmlFor="new-username" className="label">{t('users.username')}</label>
              <input id="new-username" value={formUser} onChange={(e) => setFormUser(e.target.value)} placeholder="e.g. johndoe" className="input" required />
              <p className="help min-h-[1.25rem] text-[var(--color-rose)]">{formUser ? validateUsername(formUser.trim()) || '\u00A0' : '\u00A0'}</p>
            </div>
            <div>
              <label htmlFor="new-password" className="label">{t('users.password')}</label>
              <input id="new-password" type="password" value={formPass} onChange={(e) => setFormPass(e.target.value)} placeholder="Min 6 characters" className="input" required />
              <p className="help min-h-[1.25rem] text-[var(--color-rose)]">{formPass ? validatePassword(formPass) || '\u00A0' : '\u00A0'}</p>
            </div>
            <div>
              <label className="label">{t('users.rateLimit')}</label>
              <div className="flex items-center gap-2">
                <input type="number" min={1} max={10000} value={formRate} onChange={(e) => setFormRate(e.target.value)} className="input flex-1" disabled={unlimited} />
                <label className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-xs">
                  <input type="checkbox" checked={unlimited} onChange={(e) => setUnlimited(e.target.checked)} />
                  <FiZap size={12} /> {t('users.unlimited')}
                </label>
              </div>
              <p className="help min-h-[1.25rem]">{unlimited ? t('users.noLimit') : t('users.rateHelp')}</p>
            </div>
            <div>
              <label className="label">{t('users.ipLimit')}</label>
              <div className="flex items-center gap-2">
                <input type="number" min={1} max={100} value={formIpLimit} onChange={(e) => setFormIpLimit(e.target.value)} className="input flex-1" disabled={unlimitedIp} />
                <label className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-xs">
                  <input type="checkbox" checked={unlimitedIp} onChange={(e) => setUnlimitedIp(e.target.checked)} />
                  <FiZap size={12} /> {t('users.unlimited')}
                </label>
              </div>
              <p className="help min-h-[1.25rem]">{unlimitedIp ? t('users.noLimit') : t('users.ipHelp')}</p>
            </div>
            <div>
              <label className="label">{t('users.dataLimit')} ({t('users.dataGb')})</label>
              <div className="flex items-center gap-2">
                <input type="number" min={0} step="0.5" value={formDataGb} onChange={(e) => setFormDataGb(e.target.value)} className="input flex-1" disabled={unlimitedData} placeholder="0" />
                <label className="inline-flex shrink-0 items-center gap-1 whitespace-nowrap text-xs">
                  <input type="checkbox" checked={unlimitedData} onChange={(e) => setUnlimitedData(e.target.checked)} />
                  <FiZap size={12} /> {t('users.unlimited')}
                </label>
              </div>
              <p className="help min-h-[1.25rem]">{unlimitedData ? t('users.noLimit') : fmtBytes(Math.round((parseFloat(formDataGb) || 0) * 1024 ** 3), lang)}</p>
            </div>
          </div>
          <div className="flex justify-end">
            <button type="submit" disabled={creating} className="btn btn-primary px-6">{creating ? t('users.creating') : t('users.createBtn')}</button>
          </div>
        </form>
      )}

      <section className="space-y-3">
        <div className="flex flex-col gap-3 lg:flex-row lg:items-end">
          <div className="field-wrap w-full min-w-0 flex-1">
            <span className="field-icon"><FiSearch size={14} /></span>
            <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('users.searchPh')} className="input input-with-icon" aria-label="Search users" />
          </div>
          <div className="flex flex-wrap items-end gap-2">
            <div className="min-w-0 flex-1 sm:flex-none">
              <label className="label mb-1 text-[11px]">{t('users.dateFrom')}</label>
              <input type="date" value={fromDate} onChange={(e) => setFromDate(e.target.value)} className="input h-9 w-full py-1 text-xs sm:w-[150px]" />
            </div>
            <div className="min-w-0 flex-1 sm:flex-none">
              <label className="label mb-1 text-[11px]">{t('users.dateTo')}</label>
              <input type="date" value={toDate} onChange={(e) => setToDate(e.target.value)} className="input h-9 w-full py-1 text-xs sm:w-[150px]" />
            </div>
            <button onClick={load} className="btn btn-outline btn-sm h-9 flex-1 sm:flex-none">{t('users.apply')}</button>
            {(fromDate || toDate) && (
              <button onClick={() => { setFromDate(''); setToDate('') }} className="btn btn-ghost btn-sm h-9">{t('users.clear')}</button>
            )}
          </div>
        </div>
        <div className="card overflow-hidden">
          <DataTable
            columns={columns}
            rows={filtered}
            rowKey={(u) => u.id}
            loading={loading}
            emptyTitle={t('users.noMatchTitle')}
            emptyDescription={t('users.noMatchDesc')}
            emptyIcon={<FiSearch size={16} />}
            mobileRow={(u) => (
              <div className="space-y-3">
                <div className="flex min-w-0 items-center gap-2.5">
                  <span className="grid h-8 w-8 shrink-0 place-items-center rounded-full border bg-[var(--color-raised)] text-xs font-bold">
                    {u.username[0]?.toUpperCase()}
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-sm font-semibold">{u.username}</div>
                    <div className="mono text-[10px] text-[var(--color-ink-4)]">#{u.id}</div>
                  </div>
                  <span className="badge shrink-0">{u.role}</span>
                </div>
                <div className="space-y-2 rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] px-3 py-2.5">
                  <div className="flex items-center justify-between gap-2 border-b border-[var(--color-border)] pb-2">
                    <span className="text-[10px] uppercase tracking-wide text-[var(--color-ink-4)]">{t('users.dataUsed')}</span>
                    <span className="mono text-[11px] font-semibold">
                      {fmtBytes(u.bytes_used ?? 0, lang)}
                      <span className="font-normal text-[var(--color-ink-4)]"> / {u.data_limit ? fmtBytes(u.data_limit, lang) : '∞'}</span>
                    </span>
                  </div>
                  <div className="grid grid-cols-2 gap-2">
                    <div>
                      <div className="text-[10px] uppercase tracking-wide text-[var(--color-ink-4)]">{t('users.rateLimit')}</div>
                      <div className="mono mt-0.5 text-[11px] font-semibold">{u.rate_limit === 0 ? t('users.unlimited') : `${u.rate_limit}/s`}</div>
                    </div>
                    <div className="text-end">
                      <div className="text-[10px] uppercase tracking-wide text-[var(--color-ink-4)]">IPs</div>
                      <div className="mono mt-0.5 text-[11px] font-semibold">
                        {ipCounts[u.id] ?? 0}
                        <span className="font-normal text-[var(--color-ink-4)]"> / {u.ip_limit === 0 ? '∞' : u.ip_limit}</span>
                      </div>
                    </div>
                  </div>
                </div>
                <div className="flex items-center gap-1.5">
                  <button onClick={() => setEditTarget(u)} className="btn btn-outline btn-sm flex-1 justify-center gap-1.5">
                    <FiEdit3 size={12} /> {t('users.edit')}
                  </button>
                  <button onClick={() => setRegenTarget(u)} aria-label={t('users.regenBtn')} title={t('users.regenBtn')} className="btn btn-ghost btn-sm h-9 w-9 p-0">
                    <FiKey size={13} />
                  </button>
                  <button onClick={() => setDeleteTarget(u)} disabled={u.role === 'admin'} aria-label={t('common.delete')} title={t('common.delete')} className="btn btn-danger btn-sm h-9 w-9 p-0">
                    <FiTrash2 size={13} />
                  </button>
                </div>
              </div>
            )}
          />
        </div>
      </section>

      <EditUserModal user={editTarget} open={!!editTarget} onClose={() => setEditTarget(null)} onSaved={load} />
      <ConfirmModal open={!!deleteTarget} onClose={() => setDeleteTarget(null)} onConfirm={confirmDelete} title={t('users.deleteTitle', { name: deleteTarget?.username || '' })} description={t('users.deleteDesc')} confirmText={t('users.deleteBtn')} variant="danger" />
      <Modal open={!!regenTarget} onClose={() => setRegenTarget(null)} title={t('users.regenTitle', { name: regenTarget?.username || '' })} description={t('users.regenDesc')}>
        <div className="mt-6 flex justify-end gap-2">
          <button onClick={() => setRegenTarget(null)} className="btn btn-ghost" disabled={regenLoading}>{t('common.cancel')}</button>
          <button onClick={confirmRegen} disabled={regenLoading} className="btn btn-primary inline-flex items-center gap-1">
            <FiKey size={12} /> {regenLoading ? t('common.loading') : t('users.regenBtn')}
          </button>
        </div>
      </Modal>
    </div>
  )
}
