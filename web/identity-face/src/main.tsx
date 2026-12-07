import React from 'react'
import ReactDOM from 'react-dom/client'
import './index.css'
import App from './App.tsx'
import { initTheme } from './theme'
import { initI18n } from './i18n'

// 初始化主题与语言；页面只保留 cpay-app 嵌入的人脸采集入口。
initTheme()

async function bootstrap() {
  await initI18n()

  ReactDOM.createRoot(document.getElementById('root')!).render(
    <React.StrictMode>
      <App />
    </React.StrictMode>,
  )
}

void bootstrap()
