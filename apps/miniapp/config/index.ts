import path from 'node:path';
import { defineConfig, type UserConfigExport } from '@tarojs/cli';
import { dotenvParse } from '@tarojs/helper';
import devConfig from './dev';
import prodConfig from './prod';

// 读取 .env* 中的 TARO_APP_* 变量（仅用于构建期配置；Taro CLI 也会把同名变量注入 process.env.*）。
const dotenvValues = dotenvParse(path.resolve(__dirname, '..'), ['TARO_APP_'], process.env.NODE_ENV);
const apiProxyTarget =
  process.env.TARO_APP_API_PROXY_TARGET || dotenvValues.TARO_APP_API_PROXY_TARGET || 'http://localhost:8080';

// 与 packages/api-client 的 TS 源码同仓，直接纳入编译（避免依赖预构建产物）。
const apiClientSource = path.resolve(__dirname, '../../../packages/api-client/src');

// weapp 无原生 fetch/Headers/Request/Response/FormData：openapi-fetch 依赖这些自由变量，
// 构建期用 webpack ProvidePlugin 映射到 src/services/http-polyfill.ts 的纯 JS 实现。
const httpPolyfillSource = path.resolve(__dirname, '../src/services/http-polyfill.ts');
const weappHttpPolyfillDefinitions = {
  Headers: [httpPolyfillSource, 'MiniHeaders'],
  Request: [httpPolyfillSource, 'MiniRequest'],
  Response: [httpPolyfillSource, 'MiniResponse'],
  FormData: [httpPolyfillSource, 'MiniFormData'],
};

// Taro 4 构建配置：weapp 为主构建（微信小程序），h5 为预览/测试（架构 §8.2）。
export default defineConfig<'webpack5'>(async (merge) => {
  const baseConfig: UserConfigExport<'webpack5'> = {
    projectName: 'miniapp',
    date: '2026-12-21',
    designWidth: 750,
    deviceRatio: {
      640: 2.34 / 2,
      750: 1,
      375: 2,
      828: 1.81 / 2,
    },
    sourceRoot: 'src',
    outputRoot: `dist/${process.env.TARO_ENV ?? 'weapp'}`,
    plugins: [],
    defineConstants: {},
    // 客户端可见的环境变量。未在 .env 中提供时也必须给出默认值，
    // 否则 DefinePlugin 不会替换 process.env.X，weapp 运行时会出现未定义引用。
    env: {
      TARO_APP_PRODUCT_NAME: JSON.stringify(''),
      TARO_APP_API_BASE_URL: JSON.stringify(''),
      TARO_APP_API_PROXY_TARGET: JSON.stringify(''),
    },
    copy: {
      patterns: [],
      options: {},
    },
    framework: 'react',
    compiler: {
      type: 'webpack5',
      prebundle: { enable: false },
    },
    cache: {
      enable: false,
    },
    mini: {
      compile: {
        include: [apiClientSource],
      },
      webpackChain(chain, webpack) {
        // 仅小程序构建注入 polyfill；h5 使用浏览器原生对象。
        chain.plugin('miniapp-http-polyfill').use(webpack.ProvidePlugin, [weappHttpPolyfillDefinitions]);
      },
      postcss: {
        pxtransform: {
          enable: true,
          config: {},
        },
        cssModules: {
          enable: false,
          config: {
            namingPattern: 'module',
            generateScopedName: '[name]__[local]___[hash:base64:5]',
          },
        },
      },
    },
    h5: {
      publicPath: '/',
      staticDirectory: 'static',
      router: {
        mode: 'browser',
      },
      compile: {
        include: [apiClientSource],
      },
      devServer: {
        open: false,
        // H5 预览时以 /api 为默认 baseUrl（见 src/services/url.ts），由 devServer 代理到 Go API。
        proxy: {
          '/api': {
            target: apiProxyTarget,
            changeOrigin: true,
            // webpack-dev-server 4 使用 http-proxy-middleware 2，路径重写字段为 pathRewrite。
            pathRewrite: (requestPath: string) => requestPath.replace(/^\/api/, ''),
          },
        },
      },
      compile: {
        include: [apiClientSource],
      },
      devServer: {
        open: false,
        // H5 预览时以 /api 为默认 baseUrl（见 src/services/url.ts），由 devServer 代理到 Go API。
        proxy: {
          '/api': {
            target: apiProxyTarget,
            changeOrigin: true,
            // webpack-dev-server 4 使用 http-proxy-middleware 2，路径重写字段为 pathRewrite。
            pathRewrite: (requestPath: string) => requestPath.replace(/^\/api/, ''),
          },
        },
      },
      output: {
        filename: 'js/[name].[hash:8].js',
        chunkFilename: 'js/[name].[chunkhash:8].js',
      },
      miniCssExtractPluginOption: {
        ignoreOrder: true,
        filename: 'css/[name].[hash].css',
        chunkFilename: 'css/[name].[chunkhash].css',
      },
      postcss: {
        autoprefixer: {
          enable: true,
          config: {},
        },
        cssModules: {
          enable: false,
          config: {
            namingPattern: 'module',
            generateScopedName: '[name]__[local]___[hash:base64:5]',
          },
        },
      },
    },
  };

  if (process.env.NODE_ENV === 'development') {
    return merge({}, baseConfig, devConfig);
  }
  return merge({}, baseConfig, prodConfig);
});
