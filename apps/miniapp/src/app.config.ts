export default defineAppConfig({
  // 顺序与 src/config/routes.ts 的 ALL_ROUTES 一致（首页必须排在第一位）。
  pages: [
    'pages/customer/home/index',
    'pages/customer/booking/index',
    'pages/customer/bookings/index',
    'pages/customer/review/index',
    'pages/customer/ideas/index',
    'pages/customer/profile/index',
    'pages/merchant/login/index',
    'pages/merchant/dashboard/index',
    'pages/merchant/session-edit/index',
    'pages/merchant/session-media/index',
    'pages/merchant/orders/index',
    'pages/merchant/redeem/index',
    'pages/merchant/refunds/index',
    'pages/merchant/ideas/index',
    'pages/merchant/reviews/index',
    'pages/merchant/bills/index',
    'pages/merchant/ai-material/index',
    'pages/merchant/ai-business/index',
  ],
  window: {
    backgroundTextStyle: 'light',
    navigationBarBackgroundColor: '#ffffff',
    navigationBarTitleText: '夜宵共创',
    navigationBarTextStyle: 'black',
  },
});
