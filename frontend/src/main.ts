import { createApp } from 'vue'
import { createPinia } from 'pinia'
import router from './router'
import App from './App.vue'
import { vModal } from './directives/modal'
import './style.css'

const app = createApp(App)
app.use(createPinia())
app.use(router)
app.directive('modal', vModal)
app.mount('#app')
