import { useState, useEffect, useMemo } from 'react'
import { api, type UserIP, type UserData } from '../../api'
import { useToast } from '../../components/ui/Toast'
import { Modal } from '../../components/ui/Modal'
import { PageHeader } from '../../components/ui/PageHeader'
import { StatCard } from '../../components/ui/StatCard'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { useI18n } from '../../lib/i18n'
import { fmtDateTime, fmtNumber } from '../../lib/fmt'
import { FiShield, FiPlus, FiTrash2, FiSearch, FiRefreshCw, FiUser, FiFilter, FiLayers, FiCpu } from 'react-icons/fi'

function cidrCapacity(cidr: string, lang: 'fa' | 'en'): string | null {
  const parts = cidr.trim().split('/')
  if (parts.length !== 2) return null
  const prefix = parseInt(parts[1], 10)
  if (Number.isNaN(prefix)) return null
  if (cidr.includes(':')) return `IPv6 /${prefix}`
  if (prefix < 0 || prefix > 32) return null
  return `${fmtNumber(lang, Math.pow(2, 32 - prefix))} IPs`
}

const roleLabel = (role: string, t: (k: string) => string) =>
  role === 'admin' ? t('users.admin') : t('users.user')

export default function AdminIPs() {
  const [ips, setIps] = useState<UserIP[]>([])
  const [users, setUsers] = useState<UserData[]>([])
  const [loading, setLoading] = useState(true)
  const [query, setQuery] = useState('')
  const [userFilter, setUserFilter] = useState('all')
  const [typeFilter, setTypeFilter] = useState<'all' | 'single' | 'cidr'>('all')

  const [addOpen, setAddOpen] = useState(false)
  const [newUserID, setNewUserID] = useState<number | ''>('')
  const [newIP, setNewIP] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<UserIP | null>(null)
  const [deleting, setDeleting] = useState(false)

  const { success, error } = useToast()
  const { t, lang } = useI18n()

  const loadData = async () => {
    setLoading(true)
    try {
      const [ipRes, userRes] = await Promise.all([api.listAdminIPs(), api.listUsers()])
      if (ipRes.ok && ipRes.ips) setIps(ipRes.ips)
      if (userRes.ok && userRes.users) {
        setUsers(userRes.users)
        if (newUserID === '' && userRes.users.length > 0) setNewUserID(userRes.users[0].id)
      }
    } catch {
      error(t('common.error'))
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => { loadData() }, [])

  const filtered = useMemo(() => {
    return ips.filter((item) => {
      if (userFilter !== 'all' && item.user_id !== Number(userFilter)) return false
      const isCidr = item.is_cidr || item.ip.includes('/')
      if (typeFilter === 'cidr' && !isCidr) return false
      if (typeFilter === 'single' && isCidr) return false
      if (!query.trim()) return true
      const q = query.trim().toLowerCase()
      return item.ip.toLowerCase().includes(q) || (item.username || '').toLowerCase().includes(q)
    })
  }, [ips, userFilter, typeFilter, query])

  const stats = useMemo(() => {
    let single = 0
    let cidr = 0
    for (const item of ips) (item.is_cidr || item.ip.includes('/') ? cidr++ : single++)
    return { total: ips.length, single, cidr }
  }, [ips])

  const cidrPreview = useMemo(() => (newIP.includes('/') ? cidrCapacity(newIP, lang) : null), [newIP, lang])

  const handleAdd = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newUserID || !newIP.trim()) return
    setSubmitting(true)
    try {
      const res = await api.addAdminIP({ user_id: Number(newUserID), ip: newIP.trim() })
      if (res.ok) {
        success(t('ipsAdmin.added'))
        setNewIP('')
        setAddOpen(false)
        await loadData()
      } else {
        error(res.error || t('common.error'))
      }
    } finally {
      setSubmitting(false)
    }
  }

  const handleDelete = async () => {
    if (!deleteTarget) return
    setDeleting(true)
    try {
      const res = await api.deleteAdminIP(deleteTarget.id)
      if (res.ok) {
        success(t('ipsAdmin.removed'))
        setDeleteTarget(null)
        await loadData()
      } else error(res.error || t('common.error'))
    } finally {
      setDeleting(false)
    }
  }

  const columns: Column<UserIP>[] = [
    {
      key: 'user',
      header: t('ipsAdmin.user'),
      cell: (item) => (
        <div className="flex items-center gap-2">
          <span className="grid h-6 w-6 place-items-center rounded-full border bg-[var(--color-raised)] text-[10px] font-bold">
            {(item.username || 'U').charAt(0).toUpperCase()}
          </span>
          <span className="text-xs font-semibold">{item.username || `#${item.user_id}`}</span>
        </div>
      ),
    },
    { key: 'ip', header: t('ipsAdmin.ipOrCidr'), className: 'mono ltr text-start text-sm font-semibold', cell: (item) => item.ip },
    {
      key: 'type',
      header: t('ipsAdmin.type'),
      cell: (item) => {
        const isCidr = item.is_cidr || item.ip.includes('/')
        const cap = isCidr ? cidrCapacity(item.ip, lang) : null
        return isCidr ? (
          <span className="badge bg-[var(--color-violet-soft)] text-[var(--color-violet)]">
            CIDR{cap ? ` · ${cap}` : ''}
          </span>
        ) : (
          <span className="badge">{t('ips.typeSingle')}</span>
        )
      },
    },
    { key: 'created', header: t('backup.f.createdAt'), className: 'text-xs text-[var(--color-ink-3)]', cell: (item) => fmtDateTime(lang, item.created_at) },
    {
      key: 'actions',
      header: '',
      className: 'text-end',
      cell: (item) => (
        <button onClick={() => setDeleteTarget(item)} className="btn btn-ghost btn-sm text-[var(--color-rose)]" title={t('common.delete')}>
          <FiTrash2 size={14} />
        </button>
      ),
    },
  ]

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('ipsAdmin.title')}
        subtitle={t('ipsAdmin.subtitle')}
        icon={<FiShield size={20} />}
        actions={
          <>
            <button onClick={loadData} className="btn btn-outline btn-sm inline-flex items-center gap-1.5">
              <FiRefreshCw size={13} /> {t('common.refresh')}
            </button>
            <button
              onClick={() => { if (newUserID === '' && users.length > 0) setNewUserID(users[0].id); setAddOpen(true) }}
              className="btn btn-primary btn-sm inline-flex items-center gap-1.5"
            >
              <FiPlus size={14} /> {t('ipsAdmin.addTitle')}
            </button>
          </>
        }
      />

      <div className="grid gap-3 sm:grid-cols-3">
        <StatCard label={t('ipsAdmin.records', { filtered: ips.length, total: ips.length })} value={fmtNumber(lang, stats.total)} icon={<FiLayers size={16} />} />
        <StatCard label={t('ips.typeSingle')} value={fmtNumber(lang, stats.single)} icon={<FiCpu size={16} />} tone="emerald" />
        <StatCard label={t('ips.typeCidr')} value={fmtNumber(lang, stats.cidr)} icon={<FiShield size={16} />} tone="violet" />
      </div>

      <div className="flex flex-col gap-3 md:flex-row md:items-center">
        <div className="field-wrap flex-1">
          <span className="field-icon"><FiSearch size={14} /></span>
          <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('common.search')} className="input input-with-icon text-xs" />
        </div>
        <div className="flex items-center gap-1.5">
          <FiUser size={14} className="shrink-0 text-[var(--color-ink-4)]" />
          <select value={userFilter} onChange={(e) => setUserFilter(e.target.value)} className="input min-w-[140px] px-2.5 py-1.5 text-xs">
            <option value="all">{t('common.all')}</option>
            {users.map((u) => <option key={u.id} value={String(u.id)}>{u.username}</option>)}
          </select>
        </div>
        <div className="flex items-center gap-1.5">
          <FiFilter size={14} className="shrink-0 text-[var(--color-ink-4)]" />
          <select value={typeFilter} onChange={(e) => setTypeFilter(e.target.value as 'all' | 'single' | 'cidr')} className="input px-2.5 py-1.5 text-xs">
            <option value="all">{t('common.all')}</option>
            <option value="single">{t('ips.typeSingle')}</option>
            <option value="cidr">{t('ips.typeCidr')}</option>
          </select>
        </div>
        <span className="shrink-0 text-xs text-[var(--color-ink-4)]">{t('ipsAdmin.records', { filtered: filtered.length, total: ips.length })}</span>
      </div>

      <div className="card overflow-hidden">
        <DataTable
          columns={columns}
          rows={filtered}
          rowKey={(i) => i.id}
          loading={loading}
          emptyTitle={t('ipsAdmin.empty')}
          emptyDescription={t('ipsAdmin.subtitle')}
          mobileRow={(item) => {
            const isCidr = item.is_cidr || item.ip.includes('/')
            const cap = isCidr ? cidrCapacity(item.ip, lang) : null
            return (
              <div className="flex items-center gap-3">
                <div className="min-w-0 flex-1">
                  <div className="mono ltr truncate text-sm font-semibold">{item.ip}</div>
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-[var(--color-ink-3)]">
                    <span>{item.username || `#${item.user_id}`}</span>
                    <span className="badge">{isCidr ? `CIDR${cap ? ` · ${cap}` : ''}` : t('ips.typeSingle')}</span>
                  </div>
                </div>
                <button onClick={() => setDeleteTarget(item)} aria-label={t('common.delete')} className="btn btn-ghost btn-sm h-9 w-9 shrink-0 p-0 text-[var(--color-rose)]">
                  <FiTrash2 size={14} />
                </button>
              </div>
            )
          }}
        />
      </div>

      <Modal open={addOpen} onClose={() => !submitting && setAddOpen(false)} title={t('ipsAdmin.addTitle')} description={t('ipsAdmin.addDesc')} maxWidth="max-w-md">
        <form onSubmit={handleAdd} className="space-y-4">
          <div>
            <label className="label">{t('ipsAdmin.selectUser')}</label>
            <select value={newUserID} onChange={(e) => setNewUserID(Number(e.target.value))} required className="input w-full text-xs">
              {users.map((u) => (
                <option key={u.id} value={u.id}>{u.username} ({roleLabel(u.role, t)})</option>
              ))}
            </select>
          </div>
          <div>
            <label className="label">{t('ipsAdmin.ipOrCidr')}</label>
            <input value={newIP} onChange={(e) => setNewIP(e.target.value)} placeholder="192.168.1.50 or 10.0.0.0/24" required className="input ltr w-full text-xs" />
            {cidrPreview && (
              <p className="mt-1.5 text-xs text-[var(--color-brand)]">{t('ipsAdmin.capacity')}: {cidrPreview}</p>
            )}
          </div>
          <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-3">
            <button type="button" onClick={() => setAddOpen(false)} disabled={submitting} className="btn btn-ghost text-xs">{t('common.cancel')}</button>
            <button type="submit" disabled={submitting || !newIP.trim() || !newUserID} className="btn btn-primary text-xs font-semibold">
              {submitting ? t('common.loading') : t('common.save')}
            </button>
          </div>
        </form>
      </Modal>

      <Modal open={!!deleteTarget} onClose={() => !deleting && setDeleteTarget(null)} title={t('ipsAdmin.deleteTitle')} maxWidth="max-w-md">
        <p className="text-sm leading-relaxed text-[var(--color-ink-2)]">
          {t('ipsAdmin.deleteDesc', { ip: deleteTarget?.ip || '', user: deleteTarget?.username || '' })}
        </p>
        <div className="mt-5 flex justify-end gap-2">
          <button onClick={() => setDeleteTarget(null)} disabled={deleting} className="btn btn-ghost text-xs">{t('common.cancel')}</button>
          <button onClick={handleDelete} disabled={deleting} className="btn btn-danger text-xs font-semibold inline-flex items-center gap-1">
            <FiTrash2 size={13} /> {deleting ? t('common.loading') : t('common.delete')}
          </button>
        </div>
      </Modal>
    </div>
  )
}
