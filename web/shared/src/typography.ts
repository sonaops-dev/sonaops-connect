import type { TableColumnData } from '@arco-design/web-vue'
import type { CSSProperties } from 'vue'

const bodyText: CSSProperties = {
  color: 'var(--color-text-2)',
  fontSize: '14px',
  lineHeight: '22px',
  fontWeight: 400,
}

export const descriptionText = {
  labelStyle: bodyText,
  valueStyle: { ...bodyText, color: 'var(--color-text-1)' },
}
export const columnText = { bodyCellStyle: bodyText }

export function businessColumns(columns: TableColumnData[]): TableColumnData[] {
  return columns.map((column) => ({ ...column, ...columnText }))
}
