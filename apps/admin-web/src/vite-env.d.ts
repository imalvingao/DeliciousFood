/// <reference types="vite/client" />

interface ImportMetaEnv {
  /** 产品名称（配置项，占位“夜宵共创”） */
  readonly VITE_PRODUCT_NAME?: string;
  /** API 基础地址，默认同源 /api（由 Vite 代理转发到后端） */
  readonly VITE_API_BASE_URL?: string;
}

interface ImportMeta {
  readonly env: ImportMetaEnv;
}
