import { useState, useEffect } from 'react'
import { Link } from 'react-router-dom'
import { api } from '../../api'
import { useAuth } from '../../App'
import { useToast } from '../../components/ui/Toast'
import { ConfirmModal } from '../../components/ui/Modal'
import MyIPsCard, { UsageCard } from '../../components/MyIPsCard'
import { PageHeader } from '../../components/ui/PageHeader'
import { Section } from '../../components/ui/Section'
import { useI18n } from '../../lib/i18n'
import { FiCopy, FiCheck, FiEye, FiEyeOff, FiGlobe, FiSearch, FiSend, FiBookOpen, FiRefreshCw } from 'react-icons/fi'

export default function Dashboard() {
  const [copied, setCopied] = useState(false)
  const [showKey, setShowKey] = useState(false)
  const [regenOpen, setRegenOpen] = useState(false)
  const [regenerating, setRegenerating] = useState(false)
  const [domain, setDomain] = useState('')
  const [checking, setChecking] = useState(false)
  const [checkResult, setCheckResult] = useState<{ restricted: boolean; checked: string } | null>(null)
  const { user, setUser } = useAuth()
  const { success, error } = useToast()
  const { t } = useI18n()

  useEffect(() => {}, [])

  const copyKey = async () => {
    if (!user?.api_key) return
    await navigator.clipboard.writeText(user.api_key)
    setCopied(true)
    success(t('dashboard.copiedKey'))
    setTimeout(() => setCopied(false), 2000)
  }

  const regen = async () => {
    setRegenerating(true)
    const r = await api.regenerateMyAPIKey()
    if (r.ok && r.api_key && user) {
      setUser({ ...user, api_key: r.api_key })
      success(t('dashboard.regenSuccess'))
    } else {
      error(r.error || t('common.error'))
    }
    setRegenerating(false)
    setRegenOpen(false)
  }

  const checkDomain = async () => {
    const d = domain.trim().toLowerCase()
    if (!d) return
    setChecking(true)
    const r = await api.checkDomain(d)
    if (r.ok) setCheckResult({ restricted: !!r.restricted, checked: d })
    else { error(r.error || t('common.error')); setCheckResult(null) }
    setChecking(false)
  }

  const requestDomain = async () => {
    if (!checkResult?.checked) return
    const r = await api.requestDomain(checkResult.checked)
    if (r.ok) success(t('guide.requestSent'))
    else error(r.error || t('common.error'))
  }

  const masked = user?.api_key
    ? `${user.api_key.slice(0, 8)}${'•'.repeat(16)}${user.api_key.slice(-4)}`
    : '—'

  return (
    <div className="space-y-6">
      <PageHeader
        title={t('dashboard.title')}
        subtitle={t('dashboard.subtitle')}
        icon={<FiGlobe size={20} />}
        actions={
          <Link to="/guide" className="btn btn-outline btn-sm inline-flex items-center gap-1.5 no-underline">
            <FiBookOpen size={14} /> {t('nav.guide')}
          </Link>
        }
      />

      <UsageCard />

      <Section title={t('dashboard.apiKey')}>
        <div className="card space-y-3 p-4 sm:p-5">
          <div className="flex flex-wrap items-center gap-2 rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] p-2">
            <code className="mono ltr min-w-0 flex-1 break-all px-2 py-1 text-xs font-bold select-all">{showKey ? user?.api_key : masked}</code>
            <div className="flex shrink-0 gap-1.5">
              <button onClick={() => setShowKey((v) => !v)} className="btn btn-ghost btn-sm inline-flex items-center gap-1 text-xs">
                {showKey ? <FiEyeOff size={13} /> : <FiEye size={13} />}
                {showKey ? t('dashboard.hide') : t('dashboard.reveal')}
              </button>
              <button onClick={copyKey} className="btn btn-primary btn-sm inline-flex items-center gap-1 text-xs">
                {copied ? <FiCheck size={13} /> : <FiCopy size={13} />}
                {copied ? t('common.copied') : t('common.copy')}
              </button>
            </div>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-[11px] text-[var(--color-ink-4)]">{t('dashboard.useKey')}</p>
            <button onClick={() => setRegenOpen(true)} className="btn btn-ghost btn-sm inline-flex items-center gap-1 text-xs">
              <FiRefreshCw size={12} /> {t('dashboard.regen')}
            </button>
          </div>
        </div>
      </Section>

      <MyIPsCard />

      <Section title={t('guide.domainCheck')} description={t('guide.domainCheckDesc')}>
        <div className="card space-y-3 p-4 sm:p-5">
          <div className="flex flex-wrap gap-2">
            <div className="field-wrap min-w-[220px] flex-1">
              <span className="field-icon"><FiSearch size={14} /></span>
              <input
                value={domain}
                onChange={(e) => setDomain(e.target.value)}
                onKeyDown={(e) => { if (e.key === 'Enter') checkDomain() }}
                placeholder={t('guide.enterDomain')}
                className="input input-with-icon ltr"
              />
            </div>
            <button onClick={checkDomain} disabled={checking || !domain.trim()} className="btn btn-primary inline-flex items-center gap-1">
              <FiSearch size={13} /> {checking ? t('common.loading') : t('guide.check')}
            </button>
          </div>
          {checkResult && (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] px-3 py-2.5 text-xs">
              <span className="mono">{checkResult.checked}</span>
              <span className={checkResult.restricted ? 'text-[var(--color-emerald)]' : 'text-[var(--color-amber)]'}>
                {checkResult.restricted ? t('guide.isRestricted') : t('guide.notRestricted')}
              </span>
              {!checkResult.restricted && (
                <button onClick={requestDomain} className="btn btn-outline btn-sm inline-flex items-center gap-1">
                  <FiSend size={12} /> {t('guide.request')}
                </button>
              )}
            </div>
          )}
        </div>
      </Section>

      <ConfirmModal
        open={regenOpen}
        onClose={() => setRegenOpen(false)}
        onConfirm={regen}
        title={t('dashboard.regenConfirmTitle')}
        description={t('dashboard.regenConfirmDesc')}
        confirmText={regenerating ? t('common.loading') : t('dashboard.regenYes')}
        loading={regenerating}
        variant="danger"
      />
    </div>
  )
}
