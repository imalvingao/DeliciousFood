// Package social 实现内容与共创领域（T11）：
//   - 媒体资产：media_asset 预签名上传（15 分钟有效）、直传后完成校验（sha256/MIME/大小）；
//   - 内容发布与审核：content_post 草稿/发布、moderation.auto_approve 自动通过或进入待审、
//     平台内容审核与整改；
//   - 评价与反应：review 仅限本人已核销订单提交（唯一 booking_id），低分不自动隐藏、商户回复、
//     reaction 幂等点赞/有用；
//   - 举报、审核与申诉：moderation_case 支持对象举报、平台处置（upheld/reject/restore 等）
//     与申诉（appeal_of 关联原工单），处置/申诉均写入审计日志；
//   - 共创：co_creation_idea 提交/投票/评论/商户回复/采纳/驳回/试做/上线，上线需登记命名同意记录；
//   - 分享归因与事件：签名 share_token（哈希 sharer_ref）、商户分享卡、share_event 与 event_log
//     按 dedup_key 幂等，禁止落库明文 openid/手机号；
//   - 功能开关：content.creation、content.publish、co_creation.enabled、review.enabled、
//     moderation.auto_approve 在服务层与中间件层按开关定义协同生效。
package social
