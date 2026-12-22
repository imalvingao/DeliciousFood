import { useState } from 'react';
import AppButton, { type AppButtonVariant } from './AppButton';
import { HOME_ROUTE_PATH } from '../config/routes';
import { useAuth } from '../services/auth-context';
import { safeRelaunch } from '../services/navigation';

interface LogoutButtonProps {
  /** 退出成功后跳转的页面（默认顾客端首页） */
  redirectTo?: string;
  testId?: string;
  label?: string;
  variant?: AppButtonVariant;
}

/** 退出登录：调用 T06 POST /v1/auth/logout（幂等），本地令牌必然清理并回到首页。 */
export default function LogoutButton({
  redirectTo = `/${HOME_ROUTE_PATH}`,
  testId = 'logout-button',
  label = '退出登录',
  variant = 'secondary',
}: LogoutButtonProps) {
  const auth = useAuth();
  const [busy, setBusy] = useState(false);

  const handleLogout = async () => {
    if (busy) {
      return;
    }
    setBusy(true);
    try {
      await auth.signOut();
    } finally {
      setBusy(false);
      safeRelaunch(redirectTo);
    }
  };

  return (
    <AppButton
      label={label}
      variant={variant}
      testId={testId}
      disabled={busy}
      onClick={() => {
        void handleLogout();
      }}
    />
  );
}
