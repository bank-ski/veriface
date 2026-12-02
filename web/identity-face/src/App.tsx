import { Routes, Route, Navigate } from 'react-router-dom'
import { ErrorBoundary } from './components/ErrorBoundary'
import { Layout } from './components/layout/Layout'
import { DeveloperPage } from './pages/DeveloperPage'
import { IdentityTestPage } from './pages/IdentityTestPage'
import { IdentityFacePage } from './pages/IdentityFacePage'
import { NotFoundPage } from './pages/NotFoundPage'
import { LegalPage } from './pages/LegalPage'
import { SetupPage } from './pages/SetupPage'

function App() {
  return (
    <ErrorBoundary>
    <Layout>
      <Routes>
        <Route path="/" element={<DeveloperPage />} />
        <Route path="/developer" element={<DeveloperPage />} />
        <Route path="/demo" element={<Navigate to="/demo/identity" replace />} />
        <Route path="/demo/identity" element={<IdentityTestPage />} />
        <Route path="/identity/face" element={<IdentityFacePage />} />
        <Route path="/setup" element={<SetupPage />} />
        <Route path="/legal" element={<LegalPage />} />
        <Route path="*" element={<NotFoundPage />} />
      </Routes>
    </Layout>
    </ErrorBoundary>
  )
}

export default App
