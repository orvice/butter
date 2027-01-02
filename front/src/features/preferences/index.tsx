import type { ReactNode } from 'react'
import { fonts } from '@/config/fonts'
import {
  Laptop,
  Moon,
  PanelLeft,
  PanelLeftClose,
  PanelLeftDashed,
  Sun,
} from 'lucide-react'
import { useFont } from '@/context/font-provider'
import { useLayout } from '@/context/layout-provider'
import { useTheme } from '@/context/theme-provider'
import { useSidebar } from '@/components/ui/sidebar'
import { Segmented } from '@/components/butter/list-tools'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { ConfigDrawer } from '@/components/config-drawer'

// How Butter looks on this device. Each choice holds at once.
export function PreferencesPage() {
  const { theme, setTheme } = useTheme()
  const { font, setFont } = useFont()
  const { collapsible, setCollapsible } = useLayout()
  const { isMobile, open, setOpen } = useSidebar()

  const sidebarMode = open
    ? 'expanded'
    : collapsible === 'offcanvas'
      ? 'hidden'
      : 'compact'

  const setSidebarMode = (mode: 'expanded' | 'compact' | 'hidden') => {
    if (mode === 'expanded') {
      setCollapsible('icon')
      setOpen(true)
      return
    }
    setCollapsible(mode === 'hidden' ? 'offcanvas' : 'icon')
    setOpen(false)
  }

  return (
    <Page>
      <PageHeader
        title='Preferences'
        subtitle='How Butter looks on this device. Changes apply at once.'
      />
      <PageScroll className='max-w-4xl'>
        <dl className='divide-y rounded-xl border bg-card'>
          <Preference title='Theme' description='System follows your device.'>
            <Segmented
              label='Theme'
              value={theme}
              options={[
                { value: 'light', label: 'Light', icon: <Sun /> },
                { value: 'dark', label: 'Dark', icon: <Moon /> },
                { value: 'system', label: 'System', icon: <Laptop /> },
              ]}
              onValueChange={setTheme}
            />
          </Preference>
          <Preference
            title='Font'
            description='The font of the whole dashboard.'
          >
            <Segmented
              label='Font'
              value={font}
              options={fonts.map((value) => ({
                value,
                label: value.charAt(0).toUpperCase() + value.slice(1),
              }))}
              onValueChange={setFont}
            />
          </Preference>
          {!isMobile && (
            <Preference
              title='Sidebar'
              description='How much room the navigation takes.'
            >
              <Segmented
                label='Sidebar'
                value={sidebarMode}
                options={[
                  { value: 'expanded', label: 'Expanded', icon: <PanelLeft /> },
                  {
                    value: 'compact',
                    label: 'Compact',
                    icon: <PanelLeftDashed />,
                  },
                  {
                    value: 'hidden',
                    label: 'Hidden',
                    icon: <PanelLeftClose />,
                  },
                ]}
                onValueChange={setSidebarMode}
              />
            </Preference>
          )}
          <Preference
            title='Layout'
            description='The style of the sidebar, and the direction of text.'
          >
            <ConfigDrawer />
          </Preference>
        </dl>
      </PageScroll>
    </Page>
  )
}

function Preference({
  title,
  description,
  children,
}: {
  title: string
  description: string
  children: ReactNode
}) {
  return (
    <div className='flex flex-col gap-3 px-4 py-3.5 sm:flex-row sm:items-center sm:justify-between'>
      <dt>
        <p className='text-sm font-medium'>{title}</p>
        <p className='text-[0.8rem] text-muted-foreground'>{description}</p>
      </dt>
      <dd className='min-w-0'>{children}</dd>
    </div>
  )
}
