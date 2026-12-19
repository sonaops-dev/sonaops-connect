import { locale, t } from './locale'

export function formatLimitValue(value: number, unit: string) {
  const number = value.toLocaleString(locale.value)
  return unit ? t('limits.valueWithUnit', { value: number, unit }) : number
}

// Prefer the largest exact unit so adjacent limits never look equal due to rounding.
export function displayLimit(key: string, value: number) {
  const units = key.endsWith('_ms')
    ? ([
        [86400000, t('limits.day')],
        [3600000, t('limits.hour')],
        [60000, t('limits.minute')],
        [1000, t('limits.second')],
        [1, t('limits.millisecond')],
      ] as const)
    : key.endsWith('_bytes')
      ? ([
          [1073741824, 'GiB'],
          [1048576, 'MiB'],
          [1024, 'KiB'],
          [1, 'B'],
        ] as const)
      : []
  for (const [scale, name] of units) {
    if (value >= scale && value % scale === 0) return formatLimitValue(value / scale, name)
  }
  const number = value.toLocaleString(locale.value)
  return key.endsWith('_per_minute') ? t('limits.perMinute', { value: number }) : number
}
