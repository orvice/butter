// WorkItemBlock is a work item in a message the user sent: one line that
// opens to what the agent was given. It is long, and the question below it is
// what the message is about.
export function WorkItemBlock({ text }: { text: string }) {
  const [first, second = ''] = text.split('\n', 2)
  return (
    <details className='my-2 rounded-md border border-border/70 bg-muted/35 first:mt-0 last:mb-0'>
      <summary className='cursor-pointer px-3 py-2 text-sm break-words'>
        <span className='font-medium'>{first}</span>
        {second.startsWith('Title: ') && ` ${second.slice('Title: '.length)}`}
      </summary>
      <WorkItemText text={text} />
    </details>
  )
}

/** The text as it is: nothing in it is a link, an image or Markdown. */
export function WorkItemText({ text }: { text: string }) {
  return (
    <pre className='max-h-72 scrollbar-thin overflow-y-auto border-t border-border/70 px-3 py-2 font-mono text-xs leading-5 break-words whitespace-pre-wrap'>
      {text}
    </pre>
  )
}
