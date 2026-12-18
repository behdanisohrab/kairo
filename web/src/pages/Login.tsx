import { useState } from 'react'
import { useNavigate, useLocation } from 'react-router-dom'
import { api } from '../api'
import { useAuth } from '../App'
import { useToast } from '../components/ui/Toast'
import { useI18n } from '../lib/i18n'
import { useTheme } from '../lib/theme'
import { FiEye, FiEyeOff, FiAlertCircle, FiGlobe, FiSun, FiMoon, FiShield, FiZap, FiLayers } from 'react-icons/fi'

export default function Login() {
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [showPass, setShowPass] = useState(false)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)
  const { setUser, refresh } = useAuth()
  const navigate = useNavigate()
  const loc = useLocation() as unknown as { state?: { from?: { pathname: string } } }
  const { error: toastError } = useToast()
  const { t, lang, setLang } = useI18n()
  const { resolved, toggle } = useTheme()

  const from = loc.state?.from?.pathname || null

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!username.trim() || !password) {
      setError(t('login.fillBoth'))
      return
    }
    setError('')
    setLoading(true)
    try {
      const r = await api.login(username.trim(), password)
      if (r.ok && r.user) {
        const me = await api.me()
        if (me.ok && me.user) setUser(me.user)
        else setUser({ ...r.user, api_key: '', rate_limit: 100, ip_limit: 3, created_at: new Date().toISOString() } as never)
        await refresh().catch(() => {})
        navigate(from || (r.user.role === 'admin' ? '/admin' : '/dashboard'), { replace: true })
      } else {
        const msg = r.error || t('login.invalid')
        setError(msg)
        toastError(msg)
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Something went wrong')
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="relative flex min-h-screen items-center justify-center bg-[var(--color-bg)] p-4">
      <div className="absolute top-4 end-4 flex items-center gap-1.5">
        <button onClick={() => setLang(lang === 'fa' ? 'en' : 'fa')} className="inline-flex items-center gap-1.5 rounded-lg border bg-[var(--color-surface)] px-3 py-1.5 text-xs font-medium">
          <FiGlobe size={12} /> {lang === 'fa' ? 'EN' : 'FA'}
        </button>
        <button onClick={toggle} aria-label="Toggle theme" className="grid h-8 w-8 place-items-center rounded-lg border bg-[var(--color-surface)]">
          {resolved === 'dark' ? <FiSun size={14} /> : <FiMoon size={14} />}
        </button>
      </div>

      <div className="animate-in w-full max-w-[400px] space-y-5">
        <div className="flex flex-col items-center gap-2 text-center">
          <span className="grid h-11 w-11 place-items-center rounded-xl bg-[var(--color-ink)] font-mono text-sm font-bold text-[var(--color-bg)]">k.</span>
          <div>
            <div className="mono text-base font-bold tracking-[-0.03em]">kairo</div>
            <div className="text-[11px] uppercase tracking-[0.12em] text-[var(--color-ink-4)]">{t('common.splitGateway')}</div>
          </div>
        </div>

        <div className="card p-6 sm:p-7">
          <div className="mb-5">
            <h1 className="text-[20px] font-semibold tracking-[-0.02em]">{t('login.title')}</h1>
            <p className="mt-1 text-sm text-[var(--color-ink-3)]">{t('login.subtitle')}</p>
          </div>

          {error && (
            <div role="alert" aria-live="polite" className="mb-4 flex gap-2.5 rounded-lg border border-[var(--color-rose)]/30 bg-[var(--color-rose-soft)] px-3.5 py-3 text-sm leading-5 text-[var(--color-rose)]">
              <FiAlertCircle size={15} className="mt-0.5 shrink-0" />
              <span>{error}</span>
            </div>
          )}

          <form onSubmit={submit} noValidate className="space-y-4">
            <div>
              <label htmlFor="username" className="label">{t('login.username')}</label>
              <input id="username" type="text" value={username} onChange={(e) => setUsername(e.target.value)} required autoFocus autoComplete="username" aria-invalid={error ? true : undefined} placeholder={t('login.usernamePh')} className="input" disabled={loading} />
            </div>

            <div>
              <div className="flex items-center justify-between">
                <label htmlFor="password" className="label mb-0">{t('login.password')}</label>
                <button type="button" onClick={() => setShowPass((v) => !v)} className="inline-flex items-center gap-1 text-xs font-medium text-[var(--color-brand)] hover:underline" tabIndex={-1}>
                  {showPass ? <FiEyeOff size={12} /> : <FiEye size={12} />} {showPass ? t('login.hide') : t('login.show')}
                </button>
              </div>
              <input id="password" type={showPass ? 'text' : 'password'} value={password} onChange={(e) => setPassword(e.target.value)} required autoComplete="current-password" placeholder="••••••••" className="input mt-1.5" disabled={loading} />
            </div>

            <button type="submit" disabled={loading} className="btn btn-primary w-full py-3 text-sm">
              {loading ? <><span className="h-4 w-4 animate-spin rounded-full border-2 border-white/40 border-t-white" /> {t('login.signingIn')}</> : t('login.signIn')}
            </button>
          </form>
        </div>

        <div className="flex items-center justify-center gap-4 text-[11px] text-[var(--color-ink-4)]">
          <span className="inline-flex items-center gap-1"><FiShield size={11} /> Plain + Encrypted DNS</span>
          <span className="inline-flex items-center gap-1"><FiZap size={11} /> SNI :443</span>
          <span className="inline-flex items-center gap-1"><FiLayers size={11} /> Hot reload</span>
        </div>
        <p className="text-center text-[11px] text-[var(--color-ink-4)]">{t('login.protected')}</p>
      </div>
    </div>
  )
}
