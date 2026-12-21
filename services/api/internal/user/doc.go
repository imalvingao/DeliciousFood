// Package user 用户与身份领域：user、user_identity、merchant_customer、auth_session、role_grant。
//
// 职责（架构 §3.1/§4.5/§8.1）：
//   - 当前用户上下文（/v1/auth/me、身份列表与解绑、跨平台身份绑定需显式确认且不自动合并）；
//   - 关注关系（merchant_customer：同一用户可关注多个商户，UNIQUE(merchant_id,user_id)）；
//   - 角色授权（role_grant：active_key 生成列保证同一主体同角色同范围仅一条 active，撤销留痕）；
//   - 商户资料与员工授权（/v1/merchant/profile、/v1/merchant/staff）；
//   - 平台用户管理（冻结即吊销全部会话、解冻、角色授权与撤销、授权列表）。
//
// 登录、会话签发、限流与微信授权码换取由 T06 实现；本包在 T04 提供上述接口的仓储/服务/处理器骨架，
// 所有授权判定以数据库 role_grant 为权威（不信任 session.Roles 声明或请求体中的归属字段）。
// 写操作统一在业务事务内通过 platform/audit.Record 追加 audit_log（与业务同事务提交/回滚）。
package user
