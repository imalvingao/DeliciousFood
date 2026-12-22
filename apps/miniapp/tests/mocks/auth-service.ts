// tests/mocks/auth-service.ts：复用 backend.ts 的 T06 契约替身实现。
export {
  bindIdentity,
  fetchAuthMe,
  fetchChannels,
  listIdentities,
  loginWithMock,
  loginWithPassword,
  loginWithRequest,
  loginWithWechat,
  logoutSession,
  unbindIdentity,
} from './backend';
