const UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB']

/** Writes a number of bytes in the unit that fits it, such as "1.5 MiB". */
export function formatSize(bytes: number): string {
  let value = bytes
  let unit = 0
  while (Math.round(value * 10) >= 10240 && unit < UNITS.length - 1) {
    value /= 1024
    unit++
  }
  return `${Math.round(value * 10) / 10} ${UNITS[unit]}`
}
