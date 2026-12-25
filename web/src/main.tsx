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

startTheme()
watchInstall()
startCache()
void startUpdates()

const root = document.getElementById('root')
if (!root) throw new Error('No #root in the page')
createRoot(root).render(
  <StrictMode>
    <BrowserRouter>
      <App />
    </BrowserRouter>
  </StrictMode>,
)
