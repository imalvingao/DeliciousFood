declare module '*.png';
declare module '*.jpg';
declare module '*.svg';
declare module '*.css';

declare namespace NodeJS {
  interface ProcessEnv {
    TARO_ENV: 'weapp' | 'h5' | 'swan' | 'alipay' | 'tt' | 'qq' | 'jd';
    NODE_ENV: 'development' | 'production';
    /** 产品名称（配置项，占位“夜宵共创”） */
    TARO_APP_PRODUCT_NAME?: string;
    /** API 基础地址 */
    TARO_APP_API_BASE_URL?: string;
    /** H5 devServer 代理目标（仅开发期构建配置读取） */
    TARO_APP_API_PROXY_TARGET?: string;
  }
}
