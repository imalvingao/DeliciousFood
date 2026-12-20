// Package app 负责显式构造并装配各模块依赖（禁止全局单例，见架构 §8.1）。
//
// T01 提供 API/Worker/Seed/Migrate 入口所需的最小装配；模块依赖在后续任务中逐步注入。
package app
