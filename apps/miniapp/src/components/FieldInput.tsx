import { Input, View, Text } from '@tarojs/components';

interface FieldInputProps {
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  testId?: string;
  inputName?: string;
  /** 最大输入长度；不传时沿用 Taro 默认值 140，传 -1 表示不限制。 */
  maxLength?: number;
}

/** 商户工作台表单输入：统一 label + 可访问名称 + 可选 data-testid（Playwright 定位用）。 */
export default function FieldInput({
  label,
  value,
  onChange,
  placeholder,
  testId,
  inputName,
  maxLength,
}: FieldInputProps) {
  const nativeProps: Record<string, string> = { 'aria-label': label };
  if (testId) {
    nativeProps['data-testid'] = testId;
  }
  return (
    <View className="merchant-field">
      <Text className="merchant-field__label">{label}</Text>
      <Input
        className="merchant-input"
        value={value}
        placeholder={placeholder}
        name={inputName}
        maxlength={maxLength}
        nativeProps={nativeProps}
        onInput={(event) => onChange(event.detail.value)}
      />
    </View>
  );
}
