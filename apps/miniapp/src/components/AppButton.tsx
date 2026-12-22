import { View, Text } from '@tarojs/components';
import './AppButton.css';

export type AppButtonVariant = 'primary' | 'secondary' | 'danger' | 'text';

interface AppButtonProps {
  label: string;
  onClick?: () => void;
  disabled?: boolean;
  variant?: AppButtonVariant;
  /** 用于 Playwright / 组件测试定位 */
  testId?: string;
  /** 可访问名称；缺省使用 label */
  ariaLabel?: string;
  className?: string;
}

/**
 * 跨端可点击按钮（H5 使用 View + role="button" 提供稳定无障碍语义，
 * 避免 Taro Button 自定义元素缺少 ARIA role 导致 getByRole('button') 无法命中）。
 */
export default function AppButton({
  label,
  onClick,
  disabled = false,
  variant = 'primary',
  testId,
  ariaLabel,
  className,
}: AppButtonProps) {
  const classes = [
    'app-button',
    `app-button--${variant}`,
    disabled ? 'app-button--disabled' : '',
    className ?? '',
  ]
    .filter(Boolean)
    .join(' ');
  return (
    <View
      className={classes}
      role="button"
      aria-label={ariaLabel ?? label}
      data-testid={testId}
      data-disabled={disabled ? 'true' : 'false'}
      onClick={(event) => {
        // 按钮常位于可点击卡片内部（如商户主页场次卡）；阻止冒泡，避免同时触发外层卡片跳转造成重复导航。
        (event as unknown as { stopPropagation?: () => void })?.stopPropagation?.();
        if (disabled) {
          return;
        }
        onClick?.();
      }}
    >
      <Text className="app-button__label">{label}</Text>
    </View>
  );
}
