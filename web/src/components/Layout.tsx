import { Link, useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '../App'
import { isAnyAdminUser } from '../api'
import { useState, useRef, useEffect } from 'react'
import {
  FiGrid,
  FiUsers,
  FiGlobe,
  FiActivity,
  FiBookOpen,
  FiLogOut,
  FiSun,
  FiMoon,
  FiShield,
  FiSliders,
  FiArchive,
  FiMenu,
  FiX,
  FiChevronLeft,
  FiChevronRight,
} from 'react-icons/fi'
import { useTheme } from '../lib/theme'
import { useI18n } from '../lib/i18n'

const NAV_COLLAPSED_KEY = 'kairo-nav-collapsed'

export default function Layout({ children }: { children: React.ReactNode }) {
  const { user, logout } = useAuth()
  const { resolved, toggle } = useTheme()
  const { t, lang, setLang } = useI18n()
  const loc = useLocation()
  const navigate = useNavigate()

  const [collapsed, setCollapsed] = useState<boolean>(() => localStorage.getItem(NAV_COLLAPSED_KEY) === '1')
  const [userMenuOpen, setUserMenuOpen] = useState(false)
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false)
  const userMenuRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    localStorage.setItem(NAV_COLLAPSED_KEY, collapsed ? '1' : '0')
  }, [collapsed])

  useEffect(() => {
    const onClick = (e: MouseEvent) => {
      if (userMenuRef.current && !userMenuRef.current.contains(e.target as Node)) {
        setUserMenuOpen(false)
      }
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setUserMenuOpen(false)
        setMobileMenuOpen(false)
      }
    }
    window.addEventListener('mousedown', onClick)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('mousedown', onClick)
      window.removeEventListener('keydown', onKey)
    }
  }, [])

  useEffect(() => {
    setUserMenuOpen(false)
    setMobileMenuOpen(false)
  }, [loc.pathname])

  const isAdmin = isAnyAdminUser(user)

  const adminNav = [
    { to: '/admin', label: t('nav.overview'), icon: FiGrid },
    { to: '/admin/users', label: t('nav.users'), icon: FiUsers },
    { to: '/admin/ips', label: t('nav.ips'), icon: FiShield },
    { to: '/admin/domains', label: t('nav.domains'), icon: FiGlobe },
    { to: '/traffic', label: t('nav.traffic'), icon: FiActivity },
    { to: '/admin/settings', label: t('nav.settings'), icon: FiSliders },
    { to: '/admin/backup', label: t('nav.backup'), icon: FiArchive },
    { to: '/guide', label: t('nav.guide'), icon: FiBookOpen },
  ]

  const userNav = [
    { to: '/dashboard', label: t('nav.dashboard'), icon: FiGrid },
    { to: '/traffic', label: t('nav.traffic'), icon: FiActivity },
    { to: '/guide', label: t('nav.guide'), icon: FiBookOpen },
  ]

  const navItems = isAdmin ? adminNav : userNav
  const home = isAdmin ? '/admin' : '/dashboard'
  const isActive = (to: string) => loc.pathname === to || (to !== '/admin' && loc.pathname.startsWith(to + '/'))

  const roleLabel = user?.role === 'admin' ? t('users.admin') : t('users.user')

  const handleLogout = async () => {
    await logout()
    navigate('/login', { replace: true })
  }

  const logo = (
    <span className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-[var(--color-ink)] font-mono text-xs font-bold text-[var(--color-bg)]">
      k.
    </span>
  )

  const userMenu = (
    <div
      role="menu"
      className="animate-scale absolute bottom-0 start-full z-50 ms-2 w-60 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface)] p-2 shadow-medium"
    >
      <div className="mb-1.5 rounded-lg bg-[var(--color-raised)] px-3 py-2.5">
        <div className="text-xs font-bold text-[var(--color-ink)]">{user?.username}</div>
        <div className="mt-0.5 text-[10px] text-[var(--color-ink-4)]">{roleLabel}</div>
        <div className="mono mt-1 truncate text-[11px] text-[var(--color-ink-3)] ltr">
          {user?.api_key ? `${user.api_key.slice(0, 16)}...` : '—'}
        </div>
      </div>
      <Link
        to={home}
        role="menuitem"
        className="flex items-center gap-2 rounded-lg px-3 py-2 text-xs font-medium text-[var(--color-ink-2)] no-underline transition hover:bg-[var(--color-raised)]"
      >
        <FiGrid size={14} /> {isAdmin ? t('nav.overview') : t('nav.dashboard')}
      </Link>
      <Link
        to="/guide"
        role="menuitem"
        className="flex items-center gap-2 rounded-lg px-3 py-2 text-xs font-medium text-[var(--color-ink-2)] no-underline transition hover:bg-[var(--color-raised)]"
      >
        <FiBookOpen size={14} /> {t('nav.guide')}
      </Link>
      <div className="my-1.5 h-px bg-[var(--color-border)]" />
      <button
        role="menuitem"
        onClick={handleLogout}
        className="flex w-full items-center gap-2 rounded-lg px-3 py-2 text-xs font-semibold text-[var(--color-rose)] transition hover:bg-[var(--color-rose-soft)]"
      >
        <FiLogOut size={14} /> {t('nav.signOut')}
      </button>
    </div>
  )

  return (
    <div className="min-h-screen bg-[var(--color-bg)]">
      {/* ── Desktop Sidebar ─────────────────────────────────────────── */}
      <aside
        className={`fixed inset-y-0 start-0 z-40 hidden flex-col border-e border-[var(--color-border)] bg-[var(--color-surface)] transition-[width] duration-200 ease-out lg:flex ${
          collapsed ? 'w-[76px]' : 'w-[256px]'
        }`}
      >
        <div className={`flex h-16 shrink-0 items-center border-b border-[var(--color-border)] px-4 ${collapsed ? 'justify-center' : 'justify-between'}`}>
          <Link to={home} className="group flex select-none items-center gap-2.5 no-underline" aria-label="Kairo home">
            {logo}
            {!collapsed && <span className="text-base font-extrabold leading-tight text-[var(--color-ink)]">{t('common.appName')}</span>}
          </Link>
          {!collapsed && (
            <button
              onClick={() => setCollapsed(true)}
              aria-label="Collapse menu"
              className="grid h-8 w-8 place-items-center rounded-lg text-[var(--color-ink-4)] transition hover:bg-[var(--color-raised)] hover:text-[var(--color-ink)]"
            >
              <FiChevronLeft size={16} className="flip-rtl" />
            </button>
          )}
        </div>

        <nav className="flex-1 space-y-1 overflow-y-auto px-3 py-4" aria-label="Primary">
          {navItems.map(({ to, label, icon: Icon }) => {
            const active = isActive(to)
            if (collapsed) {
              return (
                <Link
                  key={to}
                  to={to}
                  title={label}
                  aria-current={active ? 'page' : undefined}
                  className={`relative flex h-11 items-center justify-center rounded-lg no-underline transition ${
                    active
                      ? 'bg-[var(--color-brand-soft)] text-[var(--color-brand)]'
                      : 'text-[var(--color-ink-3)] hover:bg-[var(--color-raised)] hover:text-[var(--color-ink)]'
                  }`}
                >
                  {active && <span className="absolute start-0 top-1/2 h-5 w-1 -translate-y-1/2 rounded-full bg-[var(--color-brand)]" />}
                  <Icon size={19} />
                </Link>
              )
            }
            return (
              <Link
                key={to}
                to={to}
                aria-current={active ? 'page' : undefined}
                className={`flex items-center gap-3 rounded-lg px-3 py-2.5 text-sm font-semibold no-underline transition ${
                  active
                    ? 'bg-[var(--color-brand-soft)] text-[var(--color-brand)]'
                    : 'text-[var(--color-ink-3)] hover:bg-[var(--color-raised)] hover:text-[var(--color-ink)]'
                }`}
              >
                <Icon size={18} />
                <span className="truncate">{label}</span>
              </Link>
            )
          })}
        </nav>

        <div className="shrink-0 space-y-1 border-t border-[var(--color-border)] p-3">
          {collapsed ? (
            <>
              <button
                onClick={() => setCollapsed(false)}
                aria-label="Expand menu"
                className="flex h-10 w-full items-center justify-center rounded-lg text-[var(--color-ink-4)] transition hover:bg-[var(--color-raised)] hover:text-[var(--color-ink)]"
              >
                <FiChevronRight size={16} className="flip-rtl" />
              </button>
              <button
                onClick={toggle}
                aria-label="Toggle theme"
                className="flex h-10 w-full items-center justify-center rounded-lg text-[var(--color-ink-3)] transition hover:bg-[var(--color-raised)] hover:text-[var(--color-ink)]"
              >
                {resolved === 'dark' ? <FiSun size={18} /> : <FiMoon size={18} />}
              </button>
              <button
                onClick={() => setLang(lang === 'fa' ? 'en' : 'fa')}
                title="Language"
                className="flex h-10 w-full items-center justify-center rounded-lg text-[var(--color-ink-3)] transition hover:bg-[var(--color-raised)] hover:text-[var(--color-ink)]"
              >
                <FiGlobe size={18} />
              </button>
              <div className="relative" ref={userMenuRef}>
                <button
                  onClick={() => setUserMenuOpen((v) => !v)}
                  aria-haspopup="menu"
                  aria-expanded={userMenuOpen}
                  className="flex h-10 w-full items-center justify-center rounded-lg bg-[var(--color-brand-soft)] font-bold text-[var(--color-brand)]"
                >
                  <span className="text-sm">{(user?.username?.[0] || '?').toUpperCase()}</span>
                </button>
                {userMenuOpen && userMenu}
              </div>
            </>
          ) : (
            <>
              <div className="flex items-center gap-2">
                <div className="flex flex-1 items-center rounded-lg border border-[var(--color-border)] bg-[var(--color-raised)] p-0.5 text-xs">
                  <button
                    onClick={() => setLang('fa')}
                    className={`flex-1 rounded-md px-2 py-1 font-bold transition ${
                      lang === 'fa' ? 'bg-[var(--color-surface)] text-[var(--color-brand)] shadow-sm' : 'text-[var(--color-ink-4)]'
                    }`}
                  >
                    فا
                  </button>
                  <button
                    onClick={() => setLang('en')}
                    className={`flex-1 rounded-md px-2 py-1 font-bold transition ${
                      lang === 'en' ? 'bg-[var(--color-surface)] text-[var(--color-brand)] shadow-sm' : 'text-[var(--color-ink-4)]'
                    }`}
                  >
                    EN
                  </button>
                </div>
                <button
                  onClick={toggle}
                  aria-label="Toggle theme"
                  className="grid h-9 w-9 place-items-center rounded-lg border border-[var(--color-border)] text-[var(--color-ink-3)] transition hover:bg-[var(--color-raised)]"
                >
                  {resolved === 'dark' ? <FiSun size={16} /> : <FiMoon size={16} />}
                </button>
              </div>

              <div className="flex items-center gap-2.5 rounded-lg px-2 py-2">
                <span className="grid h-9 w-9 shrink-0 place-items-center rounded-lg bg-[var(--color-brand-soft)] text-xs font-bold text-[var(--color-brand)]">
                  {(user?.username?.[0] || '?').toUpperCase()}
                </span>
                <div className="min-w-0 flex-1">
                  <div className="truncate text-xs font-bold text-[var(--color-ink)]">{user?.username}</div>
                  <div className="truncate text-[10px] text-[var(--color-ink-4)]">{roleLabel}</div>
                </div>
                <button
                  onClick={handleLogout}
                  aria-label={t('nav.signOut')}
                  title={t('nav.signOut')}
                  className="grid h-9 w-9 place-items-center rounded-lg text-[var(--color-ink-3)] transition hover:bg-[var(--color-rose-soft)] hover:text-[var(--color-rose)]"
                >
                  <FiLogOut size={16} />
                </button>
              </div>
            </>
          )}
        </div>
      </aside>

      {/* ── Mobile Header ───────────────────────────────────────────── */}
      <header className="sticky top-0 z-40 border-b border-[var(--color-border)] bg-[var(--color-surface)]/90 backdrop-blur-xl lg:hidden">
        <div className="flex h-16 items-center justify-between gap-2 px-4">
          <Link to={home} className="flex items-center gap-2.5 no-underline" aria-label="Kairo home">
            {logo}
            <span className="text-base font-extrabold text-[var(--color-ink)]">{t('common.appName')}</span>
          </Link>
          <div className="flex items-center gap-1.5">
            <button
              onClick={() => setLang(lang === 'fa' ? 'en' : 'fa')}
              className="grid h-10 w-10 place-items-center rounded-lg text-xs font-bold text-[var(--color-ink-3)] transition hover:bg-[var(--color-raised)]"
            >
              {lang === 'fa' ? 'EN' : 'فا'}
            </button>
            <button
              onClick={toggle}
              aria-label="Toggle theme"
              className="grid h-10 w-10 place-items-center rounded-lg text-[var(--color-ink-3)] transition hover:bg-[var(--color-raised)]"
            >
              {resolved === 'dark' ? <FiSun size={18} /> : <FiMoon size={18} />}
            </button>
            <button
              onClick={() => setMobileMenuOpen((v) => !v)}
              aria-label={mobileMenuOpen ? 'Close menu' : 'Open menu'}
              className="grid h-10 w-10 place-items-center rounded-lg border border-[var(--color-border)] text-[var(--color-ink-2)] transition"
            >
              {mobileMenuOpen ? <FiX size={18} /> : <FiMenu size={18} />}
            </button>
          </div>
        </div>

        {mobileMenuOpen && (
          <div className="animate-in space-y-3 border-t border-[var(--color-border)] bg-[var(--color-surface)] px-4 py-4">
            <div className="flex items-center gap-2.5 rounded-xl bg-[var(--color-raised)] p-3">
              <span className="grid h-9 w-9 place-items-center rounded-lg bg-[var(--color-brand-soft)] text-sm font-bold text-[var(--color-brand)]">
                {(user?.username?.[0] || '?').toUpperCase()}
              </span>
              <div className="min-w-0">
                <div className="truncate text-sm font-bold text-[var(--color-ink)]">{user?.username}</div>
                <div className="text-xs text-[var(--color-ink-3)]">{roleLabel}</div>
              </div>
            </div>
            <button onClick={handleLogout} className="btn btn-danger btn-sm w-full justify-center text-xs">
              <FiLogOut size={14} /> {t('nav.signOut')}
            </button>
          </div>
        )}
      </header>

      {/* ── Main ─────────────────────────────────────────────────────── */}
      <div className={`transition-[padding] duration-200 ease-out ${collapsed ? 'lg:ps-[76px]' : 'lg:ps-[256px]'}`}>
        <main className="mx-auto w-full max-w-6xl flex-1 px-4 py-6 pb-28 sm:px-6 lg:pb-10">
          <div className="animate-in">{children}</div>
        </main>
      </div>

      {/* ── Mobile Bottom Navigation ─────────────────────────────────── */}
      <nav
        aria-label="Mobile navigation"
        className="safe-bottom fixed inset-x-0 bottom-0 z-40 border-t border-[var(--color-border)] bg-[var(--color-surface)]/95 backdrop-blur-xl lg:hidden"
      >
        <div className="flex h-16 items-center gap-0.5 px-1.5" style={{ minWidth: 0 }}>
          {navItems.map(({ to, label, icon: Icon }) => {
            const active = isActive(to)
            return (
              <Link
                key={to}
                to={to}
                title={label}
                aria-label={label}
                aria-current={active ? 'page' : undefined}
                className={`flex h-12 min-w-0 flex-1 items-center justify-center rounded-lg no-underline transition-colors ${
                  active ? 'text-[var(--color-brand)]' : 'text-[var(--color-ink-4)] hover:text-[var(--color-ink-2)]'
                }`}
              >
                <span className={`grid h-10 w-full max-w-[46px] place-items-center rounded-lg transition-colors ${active ? 'bg-[var(--color-brand-soft)]' : ''}`}>
                  <Icon size={20} />
                </span>
              </Link>
            )
          })}
        </div>
      </nav>
    </div>
  )
}
