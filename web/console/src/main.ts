import { createApp } from 'vue'
import '@fontsource-variable/inter/wght.css'
import '../../shared/src/arco.less'
import '../../shared/src/style.css'
import App from './App.vue'
import { initializeLocale } from '../../shared/src/locale'

createApp(App).use(initializeLocale('console')).mount('#app')
