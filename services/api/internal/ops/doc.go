// Package ops 城市运营与代理业务域（T14）：招募线索与入驻转化（agent_onboarding_lead）、
// 运营模板（operating_template）、培训任务（training_task）、巡检记录（inspection_record）、
// 服务工单（service_ticket）、代理看板与授权范围只读接口；复用 0002 的 agent、agent_city、
// merchant_agent_binding 与 role_grant（代理主体独立于平台）。
//
// 模块结构：model.go（表映射与跨域只读投影）、repo.go（仓储与事务内连接）、service.go（访问范围解析、
// 状态机与业务事务、审计快照）、handlers.go（HTTP 解析与响应）、dto.go（DTO 转换）。
package ops
