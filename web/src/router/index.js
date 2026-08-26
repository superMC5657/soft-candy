import { createRouter, createWebHistory } from 'vue-router'
import HomePage from '../views/HomePage.vue'
import ProductDetail from '../views/ProductDetail.vue'
import BuyPage from '../views/BuyPage.vue'
import OrderResult from '../views/OrderResult.vue'
import MockPayPage from '../views/MockPayPage.vue'
import FaqPage from '../views/FaqPage.vue'
import AdminLogin from '../views/admin/AdminLogin.vue'
import AdminLayout from '../views/admin/AdminLayout.vue'
import AdminOrders from '../views/admin/AdminOrders.vue'
import AdminApps from '../views/admin/AdminApps.vue'
import AdminVersions from '../views/admin/AdminVersions.vue'
import AdminLicenses from '../views/admin/AdminLicenses.vue'
import AdminAnalytics from '../views/admin/AdminAnalytics.vue'
import AdminAnalyticsOutbox from '../views/admin/AdminAnalyticsOutbox.vue'
import AdminMailOutbox from '../views/admin/AdminMailOutbox.vue'
import { getToken } from '../api/admin'

const router = createRouter({
  history: createWebHistory(),
  routes: [
    { path: '/', name: 'home', component: HomePage },
    { path: '/p/:slug', name: 'product', component: ProductDetail },
    { path: '/buy/:slug', name: 'buy', component: BuyPage },
    { path: '/order/:orderNo', name: 'order', component: OrderResult },
    // 仅 mock 阶段：模拟虎皮椒收银台，后端联调时删除
    { path: '/mock-pay/:orderNo', name: 'mock-pay', component: MockPayPage },
    { path: '/faq', name: 'faq', component: FaqPage },

    // 管理后台（共识第 6 节）
    { path: '/admin/login', name: 'admin-login', component: AdminLogin },
    {
      path: '/admin',
      component: AdminLayout,
      children: [
        { path: '', name: 'admin-orders', component: AdminOrders },
        { path: 'apps', name: 'admin-apps', component: AdminApps },
        { path: 'versions', name: 'admin-versions', component: AdminVersions },
        { path: 'licenses', name: 'admin-licenses', component: AdminLicenses },
        { path: 'analytics', name: 'admin-analytics', component: AdminAnalytics },
        { path: 'analytics-outbox', name: 'admin-analytics-outbox', component: AdminAnalyticsOutbox },
        { path: 'mail', name: 'admin-mail', component: AdminMailOutbox }
      ]
    }
  ],
  scrollBehavior(to) {
    if (to.hash) return { el: to.hash, behavior: 'smooth' }
    return { top: 0 }
  }
})

// 管理屏鉴权：无令牌踢回登录页
router.beforeEach((to) => {
  if (to.path.startsWith('/admin') && to.path !== '/admin/login' && !getToken()) {
    return '/admin/login'
  }
})

export default router
