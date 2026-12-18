import { useState, useEffect } from 'react'
import { api, type SettingsData } from '../../api'
import { useToast } from '../../components/ui/Toast'
import { PageHeader } from '../../components/ui/PageHeader'
import { Section } from '../../components/ui/Section'
import { useI18n } from '../../lib/i18n'
import { FiSliders, FiShield, FiZap, FiTrash2, FiSave, FiRefreshCw, FiAlertCircle, FiInfo } from 'react-icons/fi'

function Toggle({ checked, onChange, label }: { checked: boolean; onChange: (v: boolean) => void; label: string }) {
  return (
    <label className="inline-flex cursor-pointer select-none items-center">
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} className="sr-only peer" aria-label={label} />
      <span className="relative h-6 w-11 rounded-full bg-[var(--color-border)] transition after:absolute after:start-[2px] after:top-[2px] after:h-5 after:w-5 after:rounded-full after:bg-white after:transition-all peer-checked:bg-[var(--color-brand)] peer-checked:after:translate-x-5 rtl:peer-checked:after:-translate-x-5" />
    </label>
  )
}

export default function Settings() {
  const { t } = useI18n()
  const { success, error: toastError } = useToast()

  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [flushing, setFlushing] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const [settings, setSettings] = useState<SettingsData>({
    sni: { enable_fragmentation: true, fragment_size: 2, fragment_delay_ms: 5 },
    dns: { fastest_racing: true, serve_stale: true },
  })

  const fetchSettings = async () => {
    setLoading(true)
    setError(null)
    try {
      const res = await api.getSettings()
      if (res.ok && res.sni && res.dns) {
        setSettings({ sni: res.sni, dns: res.dns })
      } else {
        setError(res.error || t('settings.saveError'))
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : t('settings.saveError'))
    } finally {
      setLoading(false)
    }
  }
  useEffect(() => { fetchSettings() }, [])

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault()
    setSaving(true)
    try {
      const res = await api.updateSettings(settings)
      if (res.ok && res.sni && res.dns) {
        setSettings({ sni: res.sni, dns: res.dns })
        success(t('settings.saveSuccess'))
      } else {
        toastError(res.error || t('settings.saveError'))
      }
    } catch (e) {
      toastError(e instanceof Error ? e.message : t('settings.saveError'))
    } finally {
      setSaving(false)
    }
  }

  const handleFlushCache = async () => {
    setFlushing(true)
    try {
      const res = await api.flushDNSCache()
      if (res.ok) success(t('settings.flushed'))
      else toastError(res.error || 'Failed to flush cache')
    } finally {
      setFlushing(false)
    }
  }

  if (loading) {
    return (
      <div className="space-y-5">
        <div className="skeleton h-14 w-full" />
        <div className="skeleton h-48 w-full" />
        <div className="skeleton h-48 w-full" />
      </div>
    )
  }

  if (error) {
    return (
      <div className="card space-y-4 py-12 text-center">
        <div className="inline-flex h-12 w-12 items-center justify-center rounded-xl bg-[var(--color-rose-soft)] text-[var(--color-rose)]">
          <FiAlertCircle size={24} />
        </div>
        <div>
          <h2 className="text-base font-bold">{t('common.error')}</h2>
          <p className="mt-1 text-xs text-[var(--color-ink-3)]">{error}</p>
        </div>
        <button onClick={fetchSettings} className="btn btn-outline btn-sm inline-flex items-center gap-2">
          <FiRefreshCw size={14} /> {t('common.refresh')}
        </button>
      </div>
    )
  }

  return (
    <form onSubmit={handleSave} className="space-y-6">
      <PageHeader
        title={t('settings.title')}
        subtitle={t('settings.subtitle')}
        icon={<FiSliders size={20} />}
        actions={
          <button type="submit" disabled={saving} className="btn btn-primary inline-flex items-center gap-2">
            {saving ? <FiRefreshCw size={15} className="animate-spin" /> : <FiSave size={15} />}
            <span>{saving ? t('common.refreshing') : t('common.save')}</span>
          </button>
        }
      />

      <div className="card space-y-6 p-5">
        <Section title={t('settings.sniTitle')} description={t('settings.sniDesc')} className="!border-b-0 !pb-0">
          <div className="space-y-4">
            <div className="flex flex-col justify-between gap-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] p-4 sm:flex-row sm:items-center">
              <div className="flex items-start gap-2.5">
                <FiShield className="mt-0.5 shrink-0 text-[var(--color-brand)]" size={17} />
                <div>
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-semibold">{t('settings.fragEnable')}</span>
                    <span className="badge bg-[var(--color-amber-soft)] text-[var(--color-amber)]">{t('settings.fragBadge')}</span>
                  </div>
                  <p className="mt-1 max-w-2xl text-xs leading-relaxed text-[var(--color-ink-3)]">{t('settings.fragDesc')}</p>
                </div>
              </div>
              <Toggle
                checked={settings.sni.enable_fragmentation}
                onChange={(v) => setSettings({ ...settings, sni: { ...settings.sni, enable_fragmentation: v } })}
                label={t('settings.fragEnable')}
              />
            </div>

            {settings.sni.enable_fragmentation && (
              <div className="grid gap-4 sm:grid-cols-2">
                <div>
                  <label className="label">{t('settings.fragSize')}</label>
                  <input
                    type="number" min={1} max={64}
                    value={settings.sni.fragment_size}
                    onChange={(e) => setSettings({ ...settings, sni: { ...settings.sni, fragment_size: Math.max(1, Math.min(64, parseInt(e.target.value) || 2)) } })}
                    className="input mono w-full text-sm"
                  />
                  <p className="help">{t('settings.fragSizeHint')}</p>
                </div>
                <div>
                  <label className="label">{t('settings.fragDelay')}</label>
                  <input
                    type="number" min={0} max={100}
                    value={settings.sni.fragment_delay_ms}
                    onChange={(e) => setSettings({ ...settings, sni: { ...settings.sni, fragment_delay_ms: Math.max(0, Math.min(100, parseInt(e.target.value) || 0)) } })}
                    className="input mono w-full text-sm"
                  />
                  <p className="help">{t('settings.fragDelayHint')}</p>
                </div>
              </div>
            )}
          </div>
        </Section>

        <Section title={t('settings.dnsTitle')} description={t('settings.dnsDesc')} className="!border-b-0 !pb-0">
          <div className="space-y-4">
            <div className="flex flex-col justify-between gap-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] p-4 sm:flex-row sm:items-center">
              <div className="flex items-start gap-2.5">
                <FiZap className="mt-0.5 shrink-0 text-[var(--color-brand)]" size={17} />
                <div>
                  <span className="text-sm font-semibold">{t('settings.racingEnable')}</span>
                  <p className="mt-1 max-w-2xl text-xs leading-relaxed text-[var(--color-ink-3)]">{t('settings.racingDesc')}</p>
                </div>
              </div>
              <Toggle
                checked={settings.dns.fastest_racing}
                onChange={(v) => setSettings({ ...settings, dns: { ...settings.dns, fastest_racing: v } })}
                label={t('settings.racingEnable')}
              />
            </div>

            <div className="flex flex-col justify-between gap-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] p-4 sm:flex-row sm:items-center">
              <div>
                <span className="text-sm font-semibold">{t('settings.staleEnable')}</span>
                <p className="mt-1 max-w-2xl text-xs leading-relaxed text-[var(--color-ink-3)]">{t('settings.staleDesc')}</p>
              </div>
              <Toggle
                checked={settings.dns.serve_stale}
                onChange={(v) => setSettings({ ...settings, dns: { ...settings.dns, serve_stale: v } })}
                label={t('settings.staleEnable')}
              />
            </div>

            <div className="flex flex-col justify-between gap-3 border-t border-[var(--color-border)] pt-4 sm:flex-row sm:items-center">
              <div>
                <span className="text-xs font-semibold">{t('settings.flushBtn')}</span>
                <p className="mt-1 text-[11px] text-[var(--color-ink-4)]">{t('settings.flushDesc')}</p>
              </div>
              <button type="button" onClick={handleFlushCache} disabled={flushing} className="btn btn-outline btn-sm inline-flex items-center gap-1.5 self-start sm:self-auto">
                {flushing ? <FiRefreshCw size={14} className="animate-spin" /> : <FiTrash2 size={14} />}
                <span>{t('settings.flushBtn')}</span>
              </button>
            </div>
          </div>
        </Section>
      </div>

      <div className="flex items-start gap-3 rounded-lg border border-[var(--color-brand)]/20 bg-[var(--color-brand-soft)] p-4 text-xs text-[var(--color-brand)]">
        <FiInfo size={18} className="mt-0.5 shrink-0" />
        <div className="space-y-1 leading-relaxed">
          <p className="font-semibold">{t('settings.clientNoteTitle')}</p>
          <p>{t('settings.clientNote')}</p>
        </div>
      </div>
    </form>
  )
}
