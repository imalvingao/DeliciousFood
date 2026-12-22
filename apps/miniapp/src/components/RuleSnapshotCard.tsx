import { View, Text } from '@tarojs/components';
import {
  formatCancelCutoffHours,
  formatDepositRatio,
  type RuleSnapshotLike,
} from '../config/customer-flow';
import './RuleSnapshotCard.css';

interface RuleSnapshotCardProps {
  snapshot?: RuleSnapshotLike | null;
  title?: string;
  testId?: string;
  /** 是否展示“订金抵扣餐费”说明（规则确认页展示） */
  showDeductionNote?: boolean;
}

/**
 * 规则快照展示组件（T12）。
 * 规则确认页、订单详情共用同一组件，保证展示字段与 rule_snapshot 完全一致：
 * deposit_ratio_bp / cancel_cutoff_hours / refund_policy_text / missed_policy_text / rule_version。
 */
export default function RuleSnapshotCard({
  snapshot,
  title = '订金与退款规则',
  testId = 'rule-snapshot',
  showDeductionNote = false,
}: RuleSnapshotCardProps) {
  if (!snapshot) {
    return (
      <View className="rule-snapshot rule-snapshot--missing" data-testid={`${testId}-missing`}>
        <Text className="rule-snapshot__title">{title}</Text>
        <Text className="rule-snapshot__missing">规则快照缺失，请联系商户确认订金与退款规则。</Text>
      </View>
    );
  }

  return (
    <View className="rule-snapshot" data-testid={testId}>
      <View className="rule-snapshot__head">
        <Text className="rule-snapshot__title">{title}</Text>
        <Text className="rule-snapshot__version" data-testid="rule-version">
          规则版本：{snapshot.rule_version}
        </Text>
      </View>

      <View className="rule-snapshot__row">
        <Text className="rule-snapshot__label">订金比例</Text>
        <Text className="rule-snapshot__value" data-testid="rule-deposit-ratio">
          {formatDepositRatio(snapshot.deposit_ratio_bp)}
        </Text>
      </View>

      <View className="rule-snapshot__row">
        <Text className="rule-snapshot__label">取消截止</Text>
        <Text className="rule-snapshot__value" data-testid="rule-cancel-cutoff">
          {formatCancelCutoffHours(snapshot.cancel_cutoff_hours)}
        </Text>
      </View>

      {showDeductionNote ? (
        <Text className="rule-snapshot__deduction" data-testid="rule-deduction-note">
          订金抵扣说明：本次支付订金将从菜品总额中抵扣，到店只需支付剩余尾款；开席前未到店或爽约按下方爽约规则处理。
        </Text>
      ) : null}

      <View className="rule-snapshot__policy" data-testid="rule-refund-policy">
        <Text className="rule-snapshot__policy-label">退款规则</Text>
        <Text className="rule-snapshot__policy-text">{snapshot.refund_policy_text}</Text>
      </View>

      <View className="rule-snapshot__policy" data-testid="rule-missed-policy">
        <Text className="rule-snapshot__policy-label">爽约规则</Text>
        <Text className="rule-snapshot__policy-text">{snapshot.missed_policy_text}</Text>
      </View>
    </View>
  );
}
