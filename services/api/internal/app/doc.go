// Package app 负责显式构造并装配各模块依赖（禁止全局单例，见架构 §8.1）。
//
// T01 建立入口最小装配；T02 提供 HTTP 路由与中间件骨架；
// T04 装配 org/user 模块的 repo + service + handler，并通过 Server 组合进 ServerInterface。
package app
