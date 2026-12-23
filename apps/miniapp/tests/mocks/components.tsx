import type { ReactNode } from 'react';

/**
 * @tarojs/components 测试替身：以 DOM 原生元素还原 Taro 组件在本项目中的可访问语义。
 * - View：div，保留 role / aria-* / data-* / onClick；
 * - Text：span；
 * - Button：button；
 * - Navigator：带 href 的 a（阻止默认跳转，便于断言 url 与 data-testid）；
 * - Input：原生 input，支持 nativeProps（aria-label / data-testid）与 onInput({detail:{value}})。
 */

function domProps(props: Record<string, unknown>): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [key, value] of Object.entries(props)) {
    if (key === 'children' || key === 'className') {
      continue;
    }
    if (key === 'role' || key === 'id' || key === 'title' || key === 'type' || key === 'href' || key === 'name') {
      out[key] = value;
      continue;
    }
    if (key.startsWith('aria-') || key.startsWith('data-')) {
      out[key] = value;
    }
  }
  return out;
}

type BaseProps = {
  children?: ReactNode;
  className?: string;
  [key: string]: unknown;
};

export function View({ children, onClick, className, ...rest }: BaseProps) {
  return (
    <div className={className} {...domProps(rest)} onClick={onClick as never}>
      {children}
    </div>
  );
}

export function Text({ children, className, ...rest }: BaseProps) {
  return (
    <span className={className} {...domProps(rest)}>
      {children}
    </span>
  );
}

export function Button({ children, onClick, className, ...rest }: BaseProps) {
  return (
    <button type="button" className={className} {...domProps(rest)} onClick={onClick as never}>
      {children}
    </button>
  );
}

export function Navigator({
  children,
  url,
  className,
  ...rest
}: BaseProps & { url?: string }) {
  return (
    <a
      href={url}
      className={className}
      {...domProps(rest)}
      onClick={(event) => {
        event.preventDefault();
      }}
    >
      {children}
    </a>
  );
}

interface InputProps {
  value?: string;
  onInput?: (event: { detail: { value: string }; target: EventTarget | null }) => void;
  password?: boolean;
  placeholder?: string;
  name?: string;
  maxlength?: number;
  nativeProps?: Record<string, string>;
  className?: string;
}

// Taro Input 的 maxlength 默认值为 140，-1 表示不限制；测试替身按同样语义截断输入，避免组件测试漏掉截断缺陷。
const TARO_INPUT_DEFAULT_MAXLENGTH = 140;

export function Input({
  value,
  onInput,
  password,
  placeholder,
  name,
  maxlength,
  nativeProps,
  className,
}: InputProps) {
  const native = domProps(nativeProps ?? {});
  const effectiveMaxLength = maxlength ?? TARO_INPUT_DEFAULT_MAXLENGTH;
  return (
    <input
      className={className}
      type={password ? 'password' : 'text'}
      value={value ?? ''}
      placeholder={placeholder}
      name={name}
      maxLength={effectiveMaxLength >= 0 ? effectiveMaxLength : undefined}
      {...native}
      onChange={(event) => {
        const nextValue =
          effectiveMaxLength >= 0
            ? event.target.value.slice(0, effectiveMaxLength)
            : event.target.value;
        onInput?.({
          detail: { value: nextValue },
          target: event.target,
        });
      }}
    />
  );
}

interface TextareaProps {
  value?: string;
  onInput?: (event: { detail: { value: string }; target: EventTarget | null }) => void;
  placeholder?: string;
  name?: string;
  maxlength?: number;
  nativeProps?: Record<string, string>;
  className?: string;
}

export function Textarea({
  value,
  onInput,
  placeholder,
  name,
  maxlength,
  nativeProps,
  className,
}: TextareaProps) {
  const native = domProps(nativeProps ?? {});
  return (
    <textarea
      className={className}
      value={value ?? ''}
      placeholder={placeholder}
      name={name}
      maxLength={maxlength}
      {...native}
      onChange={(event) => {
        onInput?.({
          detail: { value: event.target.value },
          target: event.target,
        });
      }}
    />
  );
}

export function Image({ className, src, ...rest }: BaseProps & { src?: string }) {
  const { alt, ...domRest } = domProps(rest) as Record<string, unknown> & { alt?: string };
  return <img className={className} src={src} alt={(alt as string) ?? ''} {...domRest} />;
}

export function ScrollView({ children, className }: BaseProps) {
  return <div className={className}>{children}</div>;
}

const components = { View, Text, Button, Navigator, Input, Textarea, Image, ScrollView };
export default components;
