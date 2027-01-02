import { isValidElement, type ComponentProps, type ReactNode } from 'react'

/** The language of the fenced block that holds a work item in a message. */
export const WORK_ITEM_BLOCK = 'work-item'

// workItemText is the text of a fenced block if it holds a work item.
export function workItemText(children: ReactNode): string | null {
  if (!isValidElement<ComponentProps<'code'>>(children)) return null
  const { className, children: text } = children.props
  return className === `language-${WORK_ITEM_BLOCK}` && typeof text === 'string'
    ? text
    : null
}
