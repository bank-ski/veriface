import { ErrorBoundary } from './components/ErrorBoundary'
import { IdentityFacePage } from './pages/IdentityFacePage'

function App() {
  return (
    <ErrorBoundary>
      <IdentityFacePage />
    </ErrorBoundary>
  )
}

export default App
