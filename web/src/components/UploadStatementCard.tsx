import { useId, useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { uploadStatement } from '../api/client'
import type { UploadStatementResponse } from '../api/types'

export function UploadStatementCard() {
  const queryClient = useQueryClient()
  const formId = useId()
  const fileInputRef = useRef<HTMLInputElement>(null)

  const [file, setFile] = useState<File | null>(null)
  const [bank, setBank] = useState('')
  const [password, setPassword] = useState('')
  const [showPassword, setShowPassword] = useState(false)
  const [fieldError, setFieldError] = useState<string | null>(null)
  const [result, setResult] = useState<UploadStatementResponse | null>(null)

  const mutation = useMutation({
    mutationFn: uploadStatement,
    onSuccess: async (data) => {
      setResult(data)
      setFieldError(null)
      setPassword('')
      if (fileInputRef.current) {
        fileInputRef.current.value = ''
      }
      setFile(null)
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['transactions'] }),
        queryClient.invalidateQueries({ queryKey: ['analytics'] }),
      ])
    },
  })

  const handleSubmit = (e: React.FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    if (!file) {
      setFieldError('Choose a CSV or PDF bank statement file first.')
      fileInputRef.current?.focus()
      return
    }
    setFieldError(null)
    setResult(null)
    mutation.mutate({
      file,
      bank: bank || undefined,
      password: password || undefined,
    })
  }

  return (
    <section className="card" aria-labelledby={`${formId}-heading`}>
      <h2 id={`${formId}-heading`} className="card-title">
        Upload Statement
      </h2>

      <form
        className="form-stack"
        method="POST"
        action="/api/statements"
        aria-labelledby={`${formId}-heading`}
        onSubmit={handleSubmit}
        noValidate
      >
        <div className="field">
          <label htmlFor={`${formId}-file`}>
            Statement file (CSV or PDF) <span aria-hidden="true">*</span>
          </label>
          <input
            ref={fileInputRef}
            id={`${formId}-file`}
            name="file"
            type="file"
            accept=".csv,.pdf,text/csv,application/pdf"
            required
            aria-required="true"
            aria-invalid={fieldError ? 'true' : undefined}
            aria-describedby={`${formId}-file-hint`}
            onChange={(e) => {
              const selected = e.target.files?.[0] ?? null
              setFile(selected)
              if (selected) setFieldError(null)
            }}
          />
          <span id={`${formId}-file-hint`} className="field-hint">
            Parsed deterministically for HDFC, ICICI, and SBI; overlapping rows are deduplicated.
          </span>
        </div>

        <div className="field">
          <label htmlFor={`${formId}-bank`}>Bank (optional auto-detect)</label>
          <select
            id={`${formId}-bank`}
            name="bank"
            value={bank}
            onChange={(e) => setBank(e.target.value)}
          >
            <option value="">Auto-detect from file</option>
            <option value="hdfc">HDFC Bank</option>
            <option value="icici">ICICI Bank</option>
            <option value="sbi">State Bank of India (SBI)</option>
          </select>
        </div>

        <div className="field">
          <label htmlFor={`${formId}-password`}>PDF password (optional)</label>
          <div className="password-row">
            <input
              id={`${formId}-password`}
              name="password"
              type={showPassword ? 'text' : 'password'}
              autoComplete="off"
              aria-describedby={`${formId}-pw-hint`}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
            <button
              type="button"
              className="btn"
              aria-pressed={showPassword}
              aria-label={showPassword ? 'Hide password' : 'Show password'}
              onClick={() => setShowPassword((prev) => !prev)}
            >
              {showPassword ? 'Hide' : 'Show'}
            </button>
          </div>
          <span id={`${formId}-pw-hint`} className="field-hint">
            Required only for password-protected Indian bank PDFs.
          </span>
        </div>

        <button className="btn btn-primary" type="submit" disabled={mutation.isPending}>
          {mutation.isPending ? 'Uploading & Categorizing…' : 'Upload Statement'}
        </button>

        <div role="status" aria-live="polite">
          {fieldError && <p className="status-banner error">{fieldError}</p>}
          {mutation.isError && (
            <p className="status-banner error">
              {mutation.error instanceof Error ? mutation.error.message : 'Upload failed'}
            </p>
          )}
          {result && (
            <div className="status-banner success">
              <strong>
                {result.statement.bank.toUpperCase()} ({result.statement.format.toUpperCase()})
              </strong>{' '}
              — inserted <strong>{result.inserted_count}</strong> new, skipped{' '}
              <strong>{result.duplicate_count}</strong> duplicates.
              {result.used_llm_fallback ? ' (PDF parsed via Gemini fallback)' : ''}
            </div>
          )}
        </div>
      </form>
    </section>
  )
}
