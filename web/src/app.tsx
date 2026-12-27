import { useEffect, useRef } from 'react'
import { Link, NavLink, Route, Routes, useLocation, useNavigationType } from 'react-router'
import { pricesChecked } from './api/actions.ts'
import { checkSession, useData, useSession } from './api/cache.ts'
import type { ItemsResponse } from './api/types.ts'
import { clearAdding } from './lib/adding.ts'
import { clearDrafts } from './lib/drafts.ts'
import { chooseLabels } from './lib/labelling.ts'
import { updateNow, useUpdateReady } from './lib/updates.ts'
import { HistoryScreen } from './screens/history.tsx'
import { ItemScreen } from './screens/item.tsx'
import { Labelling } from './screens/labels.tsx'
import { ListScreen } from './screens/list.tsx'
import { LoginScreen } from './screens/login.tsx'
import { ParcelsScreen } from './screens/parcels.tsx'
import { PlanScreen } from './screens/plan.tsx'
import { ProjectsScreen } from './screens/projects.tsx'
import { SettingsScreen } from './screens/settings.tsx'
import { ShareScreen } from './screens/share.tsx'
import { ConnectionBanner, Empty } from './ui/bits.tsx'
import { Button } from './ui/button.tsx'
import { Icon, type IconName, Mark } from './ui/icons.tsx'
import { clearToasts } from './ui/toast.ts'
import { Toaster } from './ui/toaster.tsx'

const screens: { to: string; label: string; icon: IconName }[] = [
  { to: '/', label: 'List', icon: 'list' },
  { to: '/plan', label: 'Buying plan', icon: 'plan' },
  { to: '/projects', label: 'Projects', icon: 'project' },
  { to: '/parcels', label: 'Parcels', icon: 'truck' },
  { to: '/history', label: 'History', icon: 'history' },
  { to: '/settings', label: 'Settings', icon: 'settings' },
]

export function App() {
  const session = useSession()
  // What is outside the screens must not outlive the session either. When it only ran out,
  // what was being added or typed is still there after signing in again.
  useEffect(() => {
    if (session === 'out' || session === 'expired') {
      clearToasts()
      chooseLabels(null)
    }
    if (session === 'out') {
      clearAdding()
      clearDrafts()
    }
  }, [session])
  return (
    <>
      {/* Signing in happens in place, so a shared link in the address survives it. */}
      {session === 'in' ? (
        <SignedIn />
      ) : session === 'unknown' || session === 'failed' ? (
        <Starting failed={session === 'failed'} />
      ) : (
        <LoginScreen expired={session === 'expired'} />
      )}
      <Toaster />
    </>
  )
}

/** Before the first answer, on a device that has nothing saved. */
function Starting({ failed }: { failed: boolean }) {
  return (
    <main className="starting">
      <Mark size={48} />
      <p className={failed ? undefined : 'hidden'} role="status">
        {failed ? 'Shopcom has trouble starting. It tries again by itself.' : 'Opening Shopcom'}
      </p>
      {failed && (
        <Button icon="refresh" onClick={() => void checkSession()}>
          Try now
        </Button>
      )}
      <ConnectionBanner at={null} />
    </main>
  )
}

function SignedIn() {
  const at = useLiveItems()
  useRouteFocus()
  return (
    <div className="shell">
      <a className="skip" href="#main">
        Skip to content
      </a>
      <header className="topbar">
        <div className="topbar-inner">
          <Link to="/" className="brand">
            <Mark />
            <span>Shopcom</span>
          </Link>
          <nav className="nav" aria-label="Main">
            {screens.map(({ to, label, icon }) => (
              <NavLink key={to} to={to} end={to === '/'}>
                <Icon name={icon} size={22} />
                <span>{label}</span>
              </NavLink>
            ))}
          </nav>
        </div>
      </header>
      <main id="main" tabIndex={-1}>
        <UpdateBanner />
        <ConnectionBanner at={at} />
        <Routes>
          <Route path="/" element={<ListScreen />} />
          <Route path="/plan" element={<PlanScreen />} />
          <Route path="/items/:id" element={<ItemScreen />} />
          <Route path="/projects" element={<ProjectsScreen />} />
          <Route path="/parcels" element={<ParcelsScreen />} />
          <Route path="/history" element={<HistoryScreen />} />
          <Route path="/settings" element={<SettingsScreen />} />
          <Route path="/share" element={<ShareScreen />} />
          <Route path="*" element={<NotFound />} />
        </Routes>
      </main>
      <Labelling />
    </div>
  )
}

const isRunning = ({ refresh, items }: ItemsResponse) =>
  refresh.running || items.some((item) => item.status === 'searching')

/** Follows searches and refreshes while they run, on every screen, and rests when they are done. */
function useLiveItems(): number | null {
  const { data, at } = useData<ItemsResponse>('/items', { every: (seen) => isRunning(seen) && 2000 })
  const running = data !== undefined && isRunning(data)
  const wasRunning = useRef(false)
  useEffect(() => {
    if (wasRunning.current && !running) pricesChecked()
    wasRunning.current = running
  }, [running])
  return at
}

function UpdateBanner() {
  const ready = useUpdateReady()
  return (
    <div aria-live="polite">
      {ready && (
        <div className="banner">
          <Icon name="refresh" />
          <p>A new version of Shopcom is ready.</p>
          <Button size="small" onClick={updateNow}>
            Update now
          </Button>
        </div>
      )}
    </div>
  )
}

function NotFound() {
  return (
    <Empty
      page
      title="There's nothing here"
      action={
        <Link className="button" data-look="primary" to="/">
          Go to the list
        </Link>
      }
    >
      The address doesn't match any page in Shopcom.
    </Empty>
  )
}

/** After a change of page, focus its heading, so a screen reader says where you are. */
function useRouteFocus() {
  const { pathname, hash } = useLocation()
  const how = useNavigationType()
  const first = useRef(true)
  useEffect(() => {
    const heading = document.querySelector<HTMLElement>('main h1')
    document.title = heading?.textContent ? `${heading.textContent} – Shopcom` : 'Shopcom'
    if (first.current) {
      first.current = false
      return
    }
    // Going back keeps the place on the page, which the browser restores.
    if (how !== 'POP' && !hash) window.scrollTo(0, 0)
    ;(heading ?? document.getElementById('main'))?.focus({ preventScroll: true })
    // The path is not read here: a new one is the reason to run.
    // oxlint-disable-next-line react/exhaustive-effect-dependencies
  }, [pathname, hash, how])
}
