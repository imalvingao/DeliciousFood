// Taro 4 Babel 配置（babel-preset-taro 内置 React/TS/小程序编译能力）。
module.exports = {
  presets: [
    [
      'taro',
      {
        framework: 'react',
        ts: true,
        compiler: 'webpack5',
      },
    ],
  ],
};
