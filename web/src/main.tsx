import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import App from './App.tsx'
import { AuthGate } from './components/auth-gate.tsx'
import { iniciarIdioma } from './i18n/index.ts'
import { idiomaInicialDoHost, iniciarIncorporacao } from './lib/incorporacao.ts'
import './index.css'

// Escolhe o idioma antes do primeiro render para evitar flash em português e
// garantir `Accept-Language` correto. Em modo embutido, `?lang=` vem do host.
iniciarIdioma(idiomaInicialDoHost(window))

// Em modo embutido (VS Code), aplica o tema inicial do host e delega links
// externos antes do primeiro render. Fora de moldura, é no-op.
iniciarIncorporacao('app')

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <AuthGate>
      <App />
    </AuthGate>
  </StrictMode>,
)
