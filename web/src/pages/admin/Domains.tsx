import { useState, useEffect, useMemo } from 'react'
import { api, type DomainRequest, type DNSForwardRule } from '../../api'
import { useToast } from '../../components/ui/Toast'
import { PageHeader } from '../../components/ui/PageHeader'
import { DataTable, type Column } from '../../components/ui/DataTable'
import { useI18n } from '../../lib/i18n'
import { fmtDateTime } from '../../lib/fmt'
import { FiGlobe, FiPlus, FiTrash2, FiCheck, FiX, FiSearch, FiSend, FiRefreshCw, FiFastForward, FiServer, FiLayers } from 'react-icons/fi'

type Tab = 'proxied' | 'direct' | 'requests' | 'dns'

export default function Domains() {
  const [tab, setTab] = useState<Tab>('proxied')
  const [domains, setDomains] = useState<string[]>([])
  const [direct, setDirect] = useState<string[]>([])
  const [requests, setRequests] = useState<DomainRequest[]>([])
  const [rules, setRules] = useState<DNSForwardRule[]>([])
  const [query, setQuery] = useState('')
  const [addOne, setAddOne] = useState('')
  const [adding, setAdding] = useState(false)
  const [bulk, setBulk] = useState('')
  const [bulkLoading, setBulkLoading] = useState(false)
  const [grouped, setGrouped] = useState(false)
  const [dnsPattern, setDnsPattern] = useState('')
  const [dnsServers, setDnsServers] = useState('')
  const [dnsDesc, setDnsDesc] = useState('')
  const [dnsSaving, setDnsSaving] = useState(false)
  const { success, error } = useToast()
  const { t, lang } = useI18n()

  const list = tab === 'proxied' ? domains : direct

  const load = async () => {
    const [r, dr, rq, fr] = await Promise.all([
      api.restrictedList(),
      api.directList(),
      api.listDomainRequests(),
      api.listDNSForwards(),
    ])
    if (r.ok && r.data) setDomains(r.data)
    else if (!r.ok) error(r.error || 'Failed to load domains')
    if (dr.ok && dr.data) setDirect(dr.data)
    if (rq.ok && rq.requests) setRequests(rq.requests)
    if (fr.ok && fr.rules) setRules(fr.rules)
  }
  useEffect(() => { load() }, [])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return list
    return list.filter((d) => d.toLowerCase().includes(q))
  }, [list, query])

  const groups = useMemo(() => {
    const map = new Map<string, string[]>()
    for (const d of filtered) {
      const parts = d.split('.')
      const root = parts.length > 2 ? parts.slice(-2).join('.') : d
      const arr = map.get(root) ?? []
      arr.push(d)
      map.set(root, arr)
    }
    return Array.from(map.entries()).sort((a, b) => a[0].localeCompare(b[0]))
  }, [filtered])

  const addTo = async (d: string) => (tab === 'proxied' ? api.addRestricted(d) : api.addDirect(d))
  const removeFrom = async (d: string) => (tab === 'proxied' ? api.removeRestricted(d) : api.removeDirect(d))

  const handleAddOne = async (e: React.FormEvent) => {
    e.preventDefault()
    const d = addOne.trim().toLowerCase()
    if (!d) return
    setAdding(true)
    const r = await addTo(d)
    if (r.ok) { success(`Added ${d}`); setAddOne(''); load() }
    else error(r.error || 'Failed')
    setAdding(false)
  }

  const handleDelete = async (d: string) => {
    if (!confirm(`Remove ${d}?`)) return
    const r = await removeFrom(d)
    if (r.ok) { success(`Removed ${d}`); load() }
    else error(r.error || 'Failed')
  }

  const handleBulk = async () => {
    const targets = bulk.split('\n').map((s) => s.trim().toLowerCase()).filter(Boolean)
    if (!targets.length) return
    setBulkLoading(true)
    const r = tab === 'proxied' ? await api.addRestrictedBatch(targets) : await api.addDirectBatch(targets)
    if (r.ok) success(t('domains.batchAdded', { n: r.added ?? targets.length }))
    else error(r.error || 'Failed')
    setBulk('')
    setBulkLoading(false)
    load()
  }

  const handleApprove = async (id: number) => {
    const r = await api.approveDomainRequest(id)
    if (r.ok) { success(t('domains.approveSuccess')); load() }
    else error(r.error || 'Failed')
  }
  const handleReject = async (id: number) => {
    const r = await api.rejectDomainRequest(id)
    if (r.ok) { success(t('domains.rejectSuccess')); load() }
    else error(r.error || 'Failed')
  }

  const handleAddDNS = async (e: React.FormEvent) => {
    e.preventDefault()
    const ns = dnsServers.split(',').map((s) => s.trim()).filter(Boolean)
    if (!dnsPattern.trim() || !ns.length) { error('Pattern and nameservers are required'); return }
    setDnsSaving(true)
    const r = await api.addDNSForward({ pattern: dnsPattern.trim(), nameservers: ns, description: dnsDesc.trim() })
    if (r.ok) {
      success('DNS forward rule added')
      setDnsPattern(''); setDnsServers(''); setDnsDesc('')
      load()
    } else error(r.error || 'Failed')
    setDnsSaving(false)
  }

  const handleDeleteDNS = async (id: number) => {
    const r = await api.deleteDNSForward(id)
    if (r.ok) { success('DNS forward rule removed'); load() }
    else error(r.error || 'Failed')
  }

  const pending = requests.filter((r) => r.status === 'pending')
  const domainColumns: Column<string>[] = [
    { key: 'domain', header: t('common.domain'), className: 'mono text-sm', cell: (d) => d },
    {
      key: 'action',
      header: '',
      className: 'w-[1%] text-end',
      cell: (d) => (
        <button onClick={() => handleDelete(d)} className="btn btn-ghost btn-sm inline-flex items-center gap-1 text-[var(--color-rose)]">
          <FiTrash2 size={12} /> {t('domains.remove')}
        </button>
      ),
    },
  ]

  const requestColumns: Column<DomainRequest>[] = [
    { key: 'domain', header: t('common.domain'), className: 'mono text-sm font-medium', cell: (r) => r.domain },
    { key: 'user', header: t('traffic.userCol'), className: 'text-xs', cell: (r) => r.username },
    { key: 'time', header: t('traffic.timeCol'), className: 'text-xs text-[var(--color-ink-3)]', cell: (r) => fmtDateTime(lang, r.created_at) },
    {
      key: 'actions',
      header: '',
      className: 'text-end',
      cell: (r) => (
        <div className="inline-flex gap-1.5">
          <button onClick={() => handleApprove(r.id)} className="btn btn-primary btn-sm inline-flex items-center gap-1"><FiCheck size={12} /> {t('domains.approve')}</button>
          <button onClick={() => handleReject(r.id)} className="btn btn-ghost btn-sm inline-flex items-center gap-1"><FiX size={12} /> {t('domains.reject')}</button>
        </div>
      ),
    },
  ]

  const tabs: [Tab, string, number][] = [
    ['proxied', t('domains.tabProxied'), domains.length],
    ['direct', t('domains.tabDirect'), direct.length],
    ['requests', t('domains.tabRequests'), pending.length],
    ['dns', t('domains.tabDNS'), rules.length],
  ]

  return (
    <div className="space-y-5">
      <PageHeader
        title={t('domains.title')}
        icon={<FiGlobe size={20} />}
        subtitle={tab === 'proxied' ? t('domains.subtitle', { filtered: filtered.length, total: domains.length })
          : tab === 'direct' ? t('domains.subtitleDirect', { filtered: filtered.length, total: direct.length })
          : tab === 'requests' ? t('domains.requestsTitle')
          : t('domains.dnsDesc')}
        actions={<button onClick={load} className="btn btn-outline btn-sm inline-flex items-center gap-1"><FiRefreshCw size={12} /> {t('common.refresh')}</button>}
      />

      <div className="flex flex-wrap gap-1.5">
        {tabs.map(([key, label, count]) => (
          <button key={key} onClick={() => setTab(key)} className={`btn btn-sm inline-flex items-center gap-1.5 ${tab === key ? 'btn-primary' : 'btn-outline'}`}>
            {key === 'proxied' ? <FiGlobe size={12} /> : key === 'direct' ? <FiFastForward size={12} /> : key === 'requests' ? <FiSend size={12} /> : <FiServer size={12} />}
            {label}
            <span className="mono text-[10px] opacity-70">{count}</span>
          </button>
        ))}
      </div>

      {(tab === 'proxied' || tab === 'direct') && (
        <>
          {tab === 'direct' && <p className="rounded-lg border border-[var(--color-border)] bg-[var(--color-surface)] p-3 text-xs leading-relaxed text-[var(--color-ink-2)]">{t('domains.directNote')}</p>}

          <div className="card space-y-4 p-4">
            <form onSubmit={handleAddOne}>
              <label className="label flex items-center gap-1.5"><FiPlus size={13} /> {t('domains.addTitle')}</label>
              <p className="mb-2 text-xs text-[var(--color-ink-3)]">{t('domains.addDesc')}</p>
              <div className="flex gap-2">
                <div className="field-wrap flex-1">
                  <span className="field-icon"><FiGlobe size={14} /></span>
                  <input value={addOne} onChange={(e) => setAddOne(e.target.value)} placeholder={t('domains.placeholder')} className="input input-with-icon" />
                </div>
                <button type="submit" disabled={adding || !addOne.trim()} className="btn btn-primary inline-flex items-center gap-1">
                  <FiPlus size={12} /> {adding ? t('domains.adding') : t('domains.addBtn')}
                </button>
              </div>
            </form>

            <div className="border-t border-[var(--color-border)] pt-4">
              <label className="label">{t('domains.bulkTitle')}</label>
              <p className="mb-2 text-xs text-[var(--color-ink-3)]">{t('domains.bulkDesc')}</p>
              <textarea value={bulk} onChange={(e) => setBulk(e.target.value)} placeholder={t('domains.bulkPlaceholder')} rows={3} className="input font-mono text-sm" />
              <button onClick={handleBulk} disabled={bulkLoading || !bulk.trim()} className="btn btn-secondary mt-2 inline-flex items-center gap-1">
                <FiCheck size={12} /> {bulkLoading ? t('domains.applying') : t('domains.apply')}
              </button>
            </div>
          </div>

          <div className="card overflow-hidden">
            <div className="flex flex-wrap items-center gap-3 border-b border-[var(--color-border)] px-4 py-3">
              <div className="field-wrap flex-1">
                <span className="field-icon"><FiSearch size={14} /></span>
                <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('domains.filterPh')} className="input input-with-icon" />
              </div>
              <button onClick={() => setGrouped((v) => !v)} className="btn btn-outline btn-sm inline-flex items-center gap-1">
                <FiLayers size={12} /> {grouped ? t('domains.viewFlat') : t('domains.viewGrouped')}
              </button>
              <span className="text-xs text-[var(--color-ink-4)]">{filtered.length}</span>
            </div>

            {grouped ? (
              <div className="divide-y divide-[var(--color-border)]">
                {groups.length === 0 ? (
                  <p className="p-8 text-center text-sm text-[var(--color-ink-3)]">{t('domains.noDomains')}</p>
                ) : groups.map(([root, items]) => (
                  <div key={root} className="px-4 py-3">
                    <div className="mb-2 flex items-center gap-2">
                      <span className="mono text-sm font-semibold">{root}</span>
                      <span className="badge">{items.length}</span>
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {items.map((d) => (
                        <span key={d} className="inline-flex items-center gap-1 rounded-md border border-[var(--color-border)] bg-[var(--color-raised)] px-2 py-1 text-xs">
                          <span className="mono">{d === root ? t('domains.rootActive') : d.slice(0, -(root.length + 1))}</span>
                          <button onClick={() => handleDelete(d)} className="text-[var(--color-ink-4)] hover:text-[var(--color-rose)]" aria-label={`Remove ${d}`}>
                            <FiX size={11} />
                          </button>
                        </span>
                      ))}
                    </div>
                  </div>
                ))}
              </div>
            ) : (
              <DataTable
                columns={domainColumns}
                rows={filtered}
                rowKey={(d) => d}
                emptyTitle={t('domains.noDomains')}
              />
            )}
          </div>
        </>
      )}

      {tab === 'requests' && (
        <div className="card overflow-hidden">
          <DataTable
            columns={requestColumns}
            rows={pending}
            rowKey={(r) => r.id}
            emptyTitle={t('domains.noRequests')}
            emptyDescription={t('domains.requestsTitle')}
          />
        </div>
      )}

      {tab === 'dns' && (
        <>
          <form onSubmit={handleAddDNS} className="card space-y-4 p-4">
            <h3 className="flex items-center gap-1.5 text-sm font-semibold"><FiServer size={14} /> {t('domains.dnsTitle')}</h3>
            <p className="text-xs text-[var(--color-ink-3)]">{t('domains.dnsDesc')}</p>
            <div className="grid gap-3 sm:grid-cols-3">
              <div>
                <label className="label">{t('domains.dnsPattern')}</label>
                <input value={dnsPattern} onChange={(e) => setDnsPattern(e.target.value)} placeholder={t('domains.dnsPatternPh')} className="input ltr text-xs" />
              </div>
              <div>
                <label className="label">{t('domains.dnsNameservers')}</label>
                <input value={dnsServers} onChange={(e) => setDnsServers(e.target.value)} placeholder={t('domains.dnsNameserversPh')} className="input ltr text-xs" />
              </div>
              <div>
                <label className="label">{t('domains.dnsDescription')}</label>
                <input value={dnsDesc} onChange={(e) => setDnsDesc(e.target.value)} placeholder={t('domains.dnsDescriptionPh')} className="input text-xs" />
              </div>
            </div>
            <div className="flex justify-end">
              <button type="submit" disabled={dnsSaving} className="btn btn-primary inline-flex items-center gap-1">
                <FiPlus size={12} /> {dnsSaving ? t('common.loading') : t('domains.dnsAdd')}
              </button>
            </div>
          </form>

          <div className="card overflow-hidden">
            {rules.length === 0 ? (
              <p className="p-8 text-center text-sm text-[var(--color-ink-3)]">{t('domains.dnsEmpty')}</p>
            ) : (
              <div className="divide-y divide-[var(--color-border)]">
                {rules.map((r) => (
                  <div key={r.id} className="flex flex-wrap items-center gap-3 px-4 py-3">
                    <span className="mono text-sm font-semibold">{r.pattern}</span>
                    <span className="mono text-xs text-[var(--color-ink-3)]">{r.nameservers.join(', ')}</span>
                    {r.description && <span className="text-xs text-[var(--color-ink-4)]">{r.description}</span>}
                    <button onClick={() => handleDeleteDNS(r.id)} className="btn btn-ghost btn-sm ms-auto inline-flex items-center gap-1 text-[var(--color-rose)]">
                      <FiTrash2 size={12} /> {t('common.delete')}
                    </button>
                  </div>
                ))}
              </div>
            )}
          </div>
        </>
      )}
    </div>
  )
}
