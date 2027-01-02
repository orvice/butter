import { Link } from '@tanstack/react-router'
import { SquarePen } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Search } from '@/components/search'
import { Header } from './header'

// TopBar is the line above every page: the way to any other page, and to a
// new chat. What belongs to the user, such as the theme, is in the sidebar.
// Chat has its own way to a new thread, so it leaves the button out.
export function TopBar({ newChat = true }: { newChat?: boolean }) {
  return (
    <Header fixed className='h-14'>
      <Search placeholder='Search or jump to' className='min-w-0' />
      {newChat && (
        <Button size='sm' variant='secondary' className='ms-auto' asChild>
          <Link to='/chat' search={{}}>
            <SquarePen className='size-4' />
            <span className='max-sm:sr-only'>New chat</span>
          </Link>
        </Button>
      )}
    </Header>
  )
}
