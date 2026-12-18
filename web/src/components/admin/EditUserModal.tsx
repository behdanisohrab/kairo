import { useEffect, useState } from 'react'
import { Modal } from '../ui/Modal'
import { api, type UserData } from '../../api'
import { useToast } from '../ui/Toast'
import { useI18n } from '../../lib/i18n'
import { fmtBytes, gbToBytes, bytesToGb } from '../../lib/fmt'
import { FiZap } from 'react-icons/fi'

function validateUsername(v: string) {
  if (v.length < 3) return 'At least 3 characters'
  if (!/^[a-zA-Z0-9._-]+$/.test(v)) return 'Only letters, numbers, dot, dash, underscore'
  return null
}

export default function EditUserModal({
  user,
  open,
  onClose,
  onSaved,
}: {
  user: UserData | null
  open: boolean
  onClose: () => void
  onSaved: () => void
}) {
  const { success, error } = useToast()
  const { t, lang } = useI18n()

  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [rate, setRate] = useState('100')
  const [rateUnlimited, setRateUnlimited] = useState(false)
  const [ipLimit, setIpLimit] = useState('5')
  const [ipUnlimited, setIpUnlimited] = useState(false)
  const [dataGb, setDataGb] = useState('')
  const [dataUnlimited, setDataUnlimited] = useState(true)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    if (!user) return
    setUsername(user.username)
    setPassword('')
    setRate(String(user.rate_limit ?? 0))
    setRateUnlimited((user.rate_limit ?? 0) === 0)
    setIpLimit(String(user.ip_limit ?? 0))
    setIpUnlimited((user.ip_limit ?? 0) === 0)
    setDataGb(bytesToGb(user.data_limit ?? 0))
    setDataUnlimited((user.data_limit ?? 0) === 0)
  }, [user])

  const close = () => {
    if (saving) return
    onClose()
  }

  const save = async () => {
    if (!user) return

    const uErr = validateUsername(username.trim())
    if (uErr) {
      error(uErr)
      return
    }
    if (password && password.length < 6) {
      error(t('users.validationPass'))
      return
    }

    const newRate = rateUnlimited ? 0 : parseInt(rate) || 0
    const newIp = ipUnlimited ? 0 : parseInt(ipLimit) || 0
    const newData = dataUnlimited ? 0 : gbToBytes(dataGb)

    setSaving(true)
    try {
      const credChanged = username.trim() !== user.username || password !== ''
      if (credChanged) {
        const r = await api.updateUser(user.id, username.trim(), password || undefined)
        if (!r.ok) {
          error(r.error || 'Failed to update user')
          return
        }
      }

      const results = await Promise.all([
        api.updateUserRateLimit(user.id, newRate),
        api.updateUserIpLimit(user.id, newIp),
        api.updateUserDataLimit(user.id, newData),
      ])
      const failed = results.find((r) => !r.ok)
      if (failed) {
        error(failed.error || 'Failed to save limits')
        return
      }

      success(t('users.editSaved'))
      onClose()
      onSaved()
    } finally {
      setSaving(false)
    }
  }

  return (
    <Modal
      open={open}
      onClose={close}
      title={t('users.editTitle')}
      description={user ? `#${user.id} · ${user.username}` : undefined}
      maxWidth="max-w-md"
    >
      <div className="space-y-4">
        <div>
          <label className="label">{t('users.username')}</label>
          <input
            type="text"
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            className="input w-full text-sm mono ltr"
            dir="ltr"
          />
        </div>

        <div>
          <label className="label">{t('users.newPassword')}</label>
          <input
            type="password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="••••••••"
            className="input w-full text-sm mono ltr"
            dir="ltr"
          />
        </div>

        <div className="space-y-4 border-t border-[var(--color-border)] pt-4">
          <div>
            <label className="label">{t('users.rateLimit')}</label>
            <div className="flex items-center gap-2">
              <input
                type="number"
                value={rate}
                onChange={(e) => setRate(e.target.value)}
                disabled={rateUnlimited}
                className="input mono ltr flex-1 text-sm"
              />
              <label className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 text-xs text-[var(--color-ink-3)]">
                <input type="checkbox" checked={rateUnlimited} onChange={(e) => setRateUnlimited(e.target.checked)} />
                <FiZap size={12} />
                <span>{t('users.unlimited')}</span>
              </label>
            </div>
          </div>

          <div>
            <label className="label">{t('users.ipLimit')}</label>
            <div className="flex items-center gap-2">
              <input
                type="number"
                value={ipLimit}
                onChange={(e) => setIpLimit(e.target.value)}
                disabled={ipUnlimited}
                className="input mono ltr flex-1 text-sm"
              />
              <label className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 text-xs text-[var(--color-ink-3)]">
                <input type="checkbox" checked={ipUnlimited} onChange={(e) => setIpUnlimited(e.target.checked)} />
                <FiZap size={12} />
                <span>{t('users.unlimited')}</span>
              </label>
            </div>
          </div>

          <div>
            <label className="label">{t('users.dataLimit')} ({t('users.dataGb')})</label>
            <div className="flex items-center gap-2">
              <input
                type="number"
                step="0.5"
                min="0"
                value={dataGb}
                onChange={(e) => setDataGb(e.target.value)}
                disabled={dataUnlimited}
                placeholder="0"
                className="input mono ltr flex-1 text-sm"
              />
              <label className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 text-xs text-[var(--color-ink-3)]">
                <input type="checkbox" checked={dataUnlimited} onChange={(e) => setDataUnlimited(e.target.checked)} />
                <FiZap size={12} />
                <span>{t('users.unlimited')}</span>
              </label>
            </div>
            <p className="mt-1 text-[11px] text-[var(--color-ink-4)]">
              {dataUnlimited ? t('users.noLimit') : fmtBytes(gbToBytes(dataGb), lang)}
            </p>
          </div>
        </div>

        <div className="flex justify-end gap-2 border-t border-[var(--color-border)] pt-3">
          <button onClick={close} disabled={saving} className="btn btn-ghost text-xs">
            {t('common.cancel')}
          </button>
          <button onClick={save} disabled={saving} className="btn btn-primary text-xs font-semibold">
            {saving ? t('common.loading') : t('users.save')}
          </button>
        </div>
      </div>
    </Modal>
  )
}
