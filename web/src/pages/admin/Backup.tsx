import { useRef, useState, type DragEvent, type ChangeEvent } from 'react'
import { api, type BackupSummary } from '../../api'
import { useToast } from '../../components/ui/Toast'
import { Modal, ConfirmModal } from '../../components/ui/Modal'
import { PageHeader } from '../../components/ui/PageHeader'
import { useI18n } from '../../lib/i18n'
import { FiArchive, FiDownload, FiUpload, FiFileText, FiAlertTriangle, FiCheckCircle, FiRefreshCw, FiInfo, FiLock } from 'react-icons/fi'

export default function Backup() {
  const { t } = useI18n()
  const { success, error: toastError } = useToast()

  const [pw, setPw] = useState('')
  const [pwConfirm, setPwConfirm] = useState('')
  const [creating, setCreating] = useState(false)

  const [file, setFile] = useState<File | null>(null)
  const [restorePw, setRestorePw] = useState('')
  const [restoreConfig, setRestoreConfig] = useState(false)
  const [checking, setChecking] = useState(false)
  const [restoring, setRestoring] = useState(false)
  const [dragOver, setDragOver] = useState(false)
  const [summary, setSummary] = useState<BackupSummary | null>(null)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const fileInputRef = useRef<HTMLInputElement>(null)

  const download = (blob: Blob, filename: string) => {
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = filename
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
  }

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault()
    if (pw.length < 8) { toastError(t('backup.pwShort')); return }
    if (pw !== pwConfirm) { toastError(t('backup.pwMismatch')); return }
    setCreating(true)
    try {
      const res = await api.backupCreate(pw)
      if (res.ok && res.blob) {
        download(res.blob, res.filename || 'kairo-backup.kbk')
        success(t('backup.created'))
        setPw('')
        setPwConfirm('')
      } else {
        toastError(res.error || t('common.error'))
      }
    } finally {
      setCreating(false)
    }
  }

  const pickFile = (f: File | null) => {
    if (!f) return
    setFile(f)
    setSummary(null)
  }

  const onDrop = (e: DragEvent<HTMLDivElement>) => {
    e.preventDefault()
    setDragOver(false)
    pickFile(e.dataTransfer.files?.[0] || null)
  }

  const onFileChange = (e: ChangeEvent<HTMLInputElement>) => pickFile(e.target.files?.[0] || null)

  const handlePreview = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!file) { toastError(t('backup.noFile')); return }
    if (!restorePw) { toastError(t('backup.needPw')); return }
    setChecking(true)
    try {
      const res = await api.backupPreview(file, restorePw)
      if (res.ok && res.summary) setSummary(res.summary)
      else toastError(res.error || t('common.error'))
    } finally {
      setChecking(false)
    }
  }

  const handleRestore = async () => {
    if (!file || !summary) return
    setRestoring(true)
    try {
      const res = await api.backupRestore(file, restorePw, restoreConfig)
      if (res.ok) {
        success(t('backup.restored'))
        setSummary(null)
        setConfirmOpen(false)
        setFile(null)
        setRestorePw('')
        setRestoreConfig(false)
        if (fileInputRef.current) fileInputRef.current.value = ''
      } else {
        toastError(res.error || t('common.error'))
      }
    } finally {
      setRestoring(false)
    }
  }

  const fmtDate = (iso: string) => {
    try { return new Date(iso).toLocaleString() } catch { return iso }
  }

  const statRow = (label: string, value: number | string) => (
    <div className="flex items-center justify-between gap-3 border-b border-[var(--color-border)] py-2 last:border-0">
      <span className="text-xs text-[var(--color-ink-3)]">{label}</span>
      <span className="mono ltr text-xs font-bold text-[var(--color-ink)]">{value}</span>
    </div>
  )

  return (
    <div className="space-y-6">
      <PageHeader title={t('backup.title')} subtitle={t('backup.subtitle')} icon={<FiArchive size={20} />} />

      <div className="grid gap-5 lg:grid-cols-2">
        <form onSubmit={handleCreate} className="card space-y-5 p-5">
          <div className="border-b border-[var(--color-border)] pb-4">
            <h2 className="flex items-center gap-2 text-sm font-semibold">
              <FiDownload className="text-[var(--color-brand)]" size={16} /> {t('backup.createTitle')}
            </h2>
            <p className="mt-1 text-xs text-[var(--color-ink-3)]">{t('backup.createDesc')}</p>
          </div>

          <div className="space-y-4">
            <div>
              <label className="label flex items-center gap-1.5"><FiLock size={12} /> {t('backup.password')}</label>
              <input
                type="password" value={pw} onChange={(e) => setPw(e.target.value)}
                placeholder={t('backup.passwordPh')} className="input w-full text-sm" autoComplete="new-password" dir="ltr"
              />
            </div>
            <div>
              <label className="label">{t('backup.passwordConfirm')}</label>
              <input
                type="password" value={pwConfirm} onChange={(e) => setPwConfirm(e.target.value)}
                placeholder={t('backup.passwordPh')} className="input w-full text-sm" autoComplete="new-password" dir="ltr"
              />
            </div>
          </div>

          <p className="flex items-start gap-1.5 text-[11px] leading-relaxed text-[var(--color-ink-4)]">
            <FiInfo size={13} className="mt-0.5 shrink-0" /> {t('backup.createNote')}
          </p>

          <button type="submit" disabled={creating} className="btn btn-primary inline-flex w-full items-center justify-center gap-2">
            {creating ? <FiRefreshCw size={15} className="animate-spin" /> : <FiDownload size={15} />}
            <span>{creating ? t('backup.creating') : t('backup.createBtn')}</span>
          </button>
        </form>

        <form onSubmit={handlePreview} className="card space-y-5 p-5">
          <div className="border-b border-[var(--color-border)] pb-4">
            <h2 className="flex items-center gap-2 text-sm font-semibold">
              <FiUpload className="text-[var(--color-amber)]" size={16} /> {t('backup.restoreTitle')}
            </h2>
            <p className="mt-1 text-xs text-[var(--color-ink-3)]">{t('backup.restoreDesc')}</p>
          </div>

          <div
            onDragOver={(e) => { e.preventDefault(); setDragOver(true) }}
            onDragLeave={() => setDragOver(false)}
            onDrop={onDrop}
            onClick={() => fileInputRef.current?.click()}
            className={`cursor-pointer rounded-xl border-2 border-dashed p-6 text-center transition ${
              dragOver ? 'border-[var(--color-brand)] bg-[var(--color-brand-soft)]' : 'border-[var(--color-border)] bg-[var(--color-raised)] hover:border-[var(--color-border-strong)]'
            }`}
          >
            <input ref={fileInputRef} type="file" accept=".kbk,application/octet-stream" onChange={onFileChange} className="hidden" />
            <div className="flex flex-col items-center gap-2">
              <div className="grid h-10 w-10 place-items-center rounded-xl bg-[var(--color-brand-soft)] text-[var(--color-brand)]">
                <FiFileText size={20} />
              </div>
              {file ? (
                <>
                  <p className="mono ltr text-sm font-bold text-[var(--color-ink)]">{file.name}</p>
                  <p className="text-[11px] text-[var(--color-ink-4)]">{(file.size / 1024).toFixed(1)} KB</p>
                </>
              ) : (
                <>
                  <p className="text-sm font-semibold text-[var(--color-ink-2)]">{t('backup.dropzone')}</p>
                  <p className="mono ltr text-[11px] text-[var(--color-ink-4)]">kairo-backup-YYYY-MM-DD.kbk</p>
                </>
              )}
            </div>
          </div>

          <div>
            <label className="label flex items-center gap-1.5"><FiLock size={12} /> {t('backup.restorePassword')}</label>
            <input
              type="password" value={restorePw} onChange={(e) => setRestorePw(e.target.value)}
              placeholder={t('backup.passwordPh')} className="input w-full text-sm" autoComplete="off" dir="ltr"
            />
          </div>

          <label className="flex cursor-pointer select-none items-center gap-2.5">
            <input type="checkbox" checked={restoreConfig} onChange={(e) => setRestoreConfig(e.target.checked)} className="h-4 w-4 accent-[var(--color-brand)]" />
            <span className="text-xs text-[var(--color-ink-2)]">{t('backup.restoreConfig')}</span>
          </label>

          <p className="flex items-start gap-1.5 text-[11px] leading-relaxed text-[var(--color-amber)]">
            <FiAlertTriangle size={13} className="mt-0.5 shrink-0" /> {t('backup.restoreNote')}
          </p>

          <button type="submit" disabled={checking} className="btn btn-primary inline-flex w-full items-center justify-center gap-2">
            {checking ? <FiRefreshCw size={15} className="animate-spin" /> : <FiUpload size={15} />}
            <span>{checking ? t('backup.checking') : t('backup.previewBtn')}</span>
          </button>
        </form>
      </div>

      <Modal open={!!summary} onClose={() => setSummary(null)} title={t('backup.previewTitle')} description={t('backup.previewDesc')}>
        {summary && (
          <div className="space-y-4">
            <div className="rounded-xl border border-[var(--color-border)] bg-[var(--color-raised)] px-4 py-1">
              {statRow(t('backup.f.createdAt'), fmtDate(summary.created_at))}
              {statRow(t('backup.f.kairoVersion'), `v${summary.kairo_version}`)}
              {statRow(t('backup.f.users'), summary.users)}
              {statRow(t('backup.f.ips'), summary.ips)}
              {statRow(t('backup.f.domains'), summary.domains)}
              {statRow(t('backup.f.direct'), summary.direct)}
              {statRow(t('backup.f.dnsRules'), summary.dns_rules)}
              {statRow(t('backup.f.requests'), summary.domain_requests)}
              {statRow(t('backup.f.logs'), summary.connection_logs)}
              {statRow(t('backup.f.hasConfig'), summary.has_config ? t('common.yes') : t('common.no'))}
            </div>

            {summary.warnings?.length ? (
              <div className="space-y-1.5 rounded-xl border border-[var(--color-amber)]/30 bg-[var(--color-amber-soft)] p-3">
                <div className="flex items-center gap-1.5 text-xs font-bold text-[var(--color-amber)]">
                  <FiAlertTriangle size={13} /> {t('backup.warnings')}
                </div>
                <ul className="list-disc space-y-1 ps-5">
                  {summary.warnings.map((w, i) => (
                    <li key={i} className="text-[11px] leading-relaxed">{w}</li>
                  ))}
                </ul>
              </div>
            ) : null}

            <div className="flex items-center gap-2 text-[11px] text-[var(--color-ink-3)]">
              <FiCheckCircle size={13} className="text-[var(--color-emerald)]" /> {t('backup.previewOk')}
            </div>

            <div className="flex justify-end gap-2 pt-2">
              <button onClick={() => setSummary(null)} className="btn btn-ghost text-xs">{t('common.cancel')}</button>
              <button onClick={() => setConfirmOpen(true)} className="btn btn-danger inline-flex items-center gap-2 text-xs font-semibold">
                <FiUpload size={14} /> {t('backup.applyBtn')}
              </button>
            </div>
          </div>
        )}
      </Modal>

      <ConfirmModal
        open={confirmOpen}
        onClose={() => setConfirmOpen(false)}
        onConfirm={handleRestore}
        title={t('backup.confirmTitle')}
        description={t('backup.confirmDesc')}
        confirmText={restoring ? t('backup.restoring') : t('backup.confirmYes')}
        loading={restoring}
        variant="danger"
      />
    </div>
  )
}
