import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useAuth } from '@/hooks/use-auth'
import { SearchField } from '@/components/butter/list-tools'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { Rows } from '@/components/butter/rows'
import { manageSections, type ManageItem } from './items'
import { useFacts, type Fact } from './use-facts'

// Manage lists every setting on one page, with how it stands, so that what
// is missing or needs somebody shows without opening it.
export function ManagePage() {
  const { isAdmin } = useAuth()
  const facts = useFacts()
  const [query, setQuery] = useState('')
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)

  const sections = manageSections(isAdmin)
    .map((section) => ({
      ...section,
      items: section.items.filter((item) => {
        const text =
          `${item.title} ${item.description} ${section.title}`.toLowerCase()
        return words.every((word) => text.includes(word))
      }),
    }))
    .filter((section) => section.items.length > 0)

  return (
    <Page>
      <PageHeader
        title='Manage'
        subtitle='What this workspace connects to, who may use it, and how Butter looks.'
        className='max-w-5xl'
        actions={
          <SearchField
            value={query}
            onValueChange={setQuery}
            placeholder='Search settings'
            className='sm:w-64'
          />
        }
      />
      <PageScroll className='max-w-5xl space-y-7 pb-6'>
        {sections.length === 0 && (
          <p className='py-16 text-center text-sm text-muted-foreground'>
            No settings match your search.
          </p>
        )}
        {sections.map((section) => (
          <section key={section.title}>
            <h2 className='mb-2.5 text-sm font-semibold'>{section.title}</h2>
            <Rows label={section.title}>
              {section.items.map((item) => (
                <ManageRow
                  key={item.title}
                  item={item}
                  fact={facts[item.to as string]}
                />
              ))}
            </Rows>
          </section>
        ))}
      </PageScroll>
    </Page>
  )
}

function ManageRow({ item, fact }: { item: ManageItem; fact?: Fact }) {
  return (
    <li>
      <Link
        to={item.to}
        className='flex items-center gap-3.5 px-4 py-2.5 text-sm transition-colors outline-none hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset'
      >
        <item.icon
          aria-hidden
          className='size-4 shrink-0 text-muted-foreground'
        />
        <span className='shrink-0 font-medium lg:w-52'>{item.title}</span>
        <span className='min-w-0 flex-1 truncate text-[0.8rem] text-muted-foreground max-lg:invisible'>
          {item.description}
        </span>
        <span className='flex shrink-0 gap-2.5 text-[0.8rem] text-muted-foreground tabular-nums'>
          {fact?.attention && (
            <span className='text-warning-foreground'>{fact.attention}</span>
          )}
          {fact?.text && (
            <span className={fact.attention ? 'max-sm:hidden' : undefined}>
              {fact.text}
            </span>
          )}
        </span>
      </Link>
    </li>
  )
}
