import { createApp } from 'vue'
import './styles/tokens.css'
import './styles/base.css'
import './styles/app.css'
import App from './App.vue'
import { installBackButton } from './lib/back'
import { installLongPress } from './lib/longPress'
import { installFormValidation } from './lib/validate'

installFormValidation()
installBackButton()
installLongPress()

createApp(App).mount('#app')
