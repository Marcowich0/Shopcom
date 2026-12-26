import '@fontsource-variable/hanken-grotesk/wght.css'
import './styles/tokens.css'
import './styles/base.css'
import './styles/ui.css'
import './styles/shell.css'
import './styles/list.css'
import './styles/plan.css'
import './styles/item.css'
import './styles/pages.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { startCache } from './api/cache.ts'
import { App } from './app.tsx'
import { watchInstall } from './lib/install.ts'
import { startTheme } from './lib/theme.ts'
import { startUpdates } from './lib/updates.ts'
import { SharedOrderPage } from './screens/shared-order.tsx'

// The person who opens a shared order has no login. For them, nothing is installed, kept on
// the device or asked for besides that order.
const shared = /^\/o\/([^/]+)\/?$/.exec(location.pathname)?.[1]

startTheme()
if (!shared) {
  watchInstall()
  startCache()
  void startUpdates()
}

const root = document.getElementById('root')
if (!root) throw new Error('No #root in the page')
createRoot(root).render(
  <StrictMode>
    {shared ? (
      <SharedOrderPage token={shared} />
    ) : (
      <BrowserRouter>
        <App />
      </BrowserRouter>
    )}
  </StrictMode>,
)
