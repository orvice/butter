import type { ReactNode } from 'react'

// DialOption is one option of a dial (DialPicker).
export interface DialOption {
  value: string
  label: string
  // name is how assistive technology reads the option; the label by default.
  name?: string
  // detail is the line under the label while the option is under the needle.
  detail?: string
  // group is shown where the group begins on the tape, so its options have to
  // be next to each other. An icon takes its place.
  group?: string
  icon?: ReactNode
  disabled?: boolean
  testId?: string
}

// matchingOptions are the options that have every word of query, in their
// order.
export function matchingOptions(
  options: readonly DialOption[],
  query: string
): readonly DialOption[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  if (words.length === 0) return options
  return options.filter((option) => {
    const text = [option.label, option.detail, option.group]
      .join(' ')
      .toLowerCase()
    return words.every((word) => text.includes(word))
  })
}

// stepOption is the option a key goes to from current, which stops at the
// ends.
export function stepOption(
  options: readonly DialOption[],
  current: DialOption | undefined,
  key: string
): DialOption | undefined {
  const at = current ? options.indexOf(current) : 0
  switch (key) {
    case 'Home':
      return options[0]
    case 'End':
      return options[options.length - 1]
    case 'ArrowLeft':
    case 'ArrowUp':
      return options[Math.max(at - 1, 0)]
    default:
      return options[Math.min(at + 1, options.length - 1)]
  }
}
