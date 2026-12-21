// Package org 组织领域（管理侧）：平台/城市/代理/商户/绑定/功能开关/试点头部白名单/审计日志查询。
//
// T04 按架构 §2.2 A 组与 §8.1 落地 model.go（表映射）、repo.go（GORM 查询）、service.go（校验与事务编排）、
// dto.go（Jackson 风格 DTO 转换）与 handlers.go（HTTP 处理器）；由 internal/app.NewServer 显式装配。
//
// 职责边界：
//   - 平台/城市/商户/代理的 CRUD、商户归属绑定与城市转移（归属一致性在服务端校验，不信任 body 中的归属）；
//   - 功能开关的平台级读取、写入（config_version 单调递增）、历史、kill 与回滚；开关求值/FeatureGuard、
//     白名单入站拦截与审计日志写入的统一平台能力由 T05 在 internal/platform/featureflag、audit、pilot 提供；
//   - 本模块写操作在业务事务内调用 platform/audit.Record 追加审计日志（audit_log 仅追加）。
package org
