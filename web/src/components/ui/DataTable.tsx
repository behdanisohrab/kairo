import type { ReactNode } from 'react'
import { EmptyState } from './EmptyState'

export interface Column<T> {
  key: string
  header: string
  cell: (row: T) => ReactNode
  className?: string
  headerClassName?: string
}

// DataTable is the single table primitive for data pages: one responsive table
// with built-in loading and empty states, plus an optional compact mobile list.
export function DataTable<T>({
  columns,
  rows,
  rowKey,
  loading = false,
  emptyTitle,
  emptyDescription,
  emptyIcon,
  emptyAction,
  mobileRow,
  onRowClick,
}: {
  columns: Column<T>[]
  rows: T[]
  rowKey: (row: T) => string | number
  loading?: boolean
  emptyTitle?: string
  emptyDescription?: string
  emptyIcon?: ReactNode
  emptyAction?: ReactNode
  mobileRow?: (row: T) => ReactNode
  onRowClick?: (row: T) => void
}) {
  if (loading) {
    return (
      <div className="space-y-2 py-4">
        {Array.from({ length: 4 }).map((_, i) => (
          <div key={i} className="skeleton h-10 w-full" />
        ))}
      </div>
    )
  }

  if (rows.length === 0) {
    return (
      <div className="py-4">
        <EmptyState title={emptyTitle ?? 'No data'} description={emptyDescription} icon={emptyIcon} action={emptyAction} />
      </div>
    )
  }

  return (
    <>
      {mobileRow && (
        <div className="divide-y divide-[var(--color-border)] md:hidden">
          {rows.map((row) => (
            <div key={rowKey(row)} className="px-4 py-3">
              {mobileRow(row)}
            </div>
          ))}
        </div>
      )}
      <div className={`table-wrap ${mobileRow ? 'hidden md:block' : ''}`}>
        <table className="table">
          <thead>
            <tr>
              {columns.map((col) => (
                <th key={col.key} className={`${col.className ?? ''} ${col.headerClassName ?? ''}`}>
                  {col.header}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr
                key={rowKey(row)}
                onClick={onRowClick ? () => onRowClick(row) : undefined}
                className={onRowClick ? 'cursor-pointer' : undefined}
              >
                {columns.map((col) => (
                  <td key={col.key} className={col.className}>
                    {col.cell(row)}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  )
}
