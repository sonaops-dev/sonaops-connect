import { locale } from './locale'

// Prefer the largest exact unit so adjacent limits never look equal due to rounding.
export function displayLimit(key: string, value: number) {
  const zh = locale.value === 'zh-CN'
  const units = key.endsWith('_ms')
    ? ([
        [3600000, zh ? '小时' : 'h'],
        [60000, zh ? '分钟' : 'min'],
        [1000, zh ? '秒' : 's'],
        [1, zh ? '毫秒' : 'ms'],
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
    if (value >= scale && value % scale === 0)
      return (value / scale).toLocaleString(locale.value) + ' ' + name
  }
  return (
    value.toLocaleString(locale.value) +
    (key.endsWith('_per_minute') ? (zh ? ' 次/分钟' : ' /min') : '')
  )
}
