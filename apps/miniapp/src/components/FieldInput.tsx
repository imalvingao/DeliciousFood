import { Input, View, Text } from '@tarojs/components';

interface FieldInputProps {
  label: string;
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  testId?: string;
  inputName?: string;
}

/** 商户工作台表单输入：统一 label + 可访问名称 + 可选 data-testid（Playwright 定位用）。 */
export default function FieldInput({
  label,
  value,
  onChange,
  placeholder,
  testId,
  inputName,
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
        nativeProps={nativeProps}
        onInput={(event) => onChange(event.detail.value)}
      />
    </View>
  );
}
