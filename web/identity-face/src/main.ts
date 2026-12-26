import { createApp } from 'vue'
import App from './App.vue'
import { initLocale } from './lib/locale'
import './styles/base.css'
import './styles/identity-face.css'
import './styles/liveness.css'

initLocale(window.location.search)
createApp(App).mount('#app')
