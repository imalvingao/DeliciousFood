import { useQuery } from '@tanstack/react-query';
import { Tag, Typography } from 'antd';
import { formatFenAsYuan, resolveProductName, SAAS_DAY_FEE_FEN } from '@/lib/product';

const { Title, Paragraph } = Typography;

/**
 * 运营后台首页占位（T01 运行骨架）。
 * 实际业务页面由后续任务按架构 §11 交付。
 */
export default function HomePage() {
  const productName = resolveProductName(import.meta.env.VITE_PRODUCT_NAME);
  const health = useQuery({
    queryKey: ['healthz'],
    queryFn: async () => {
      const res = await fetch('/healthz');
      if (!res.ok) throw new Error(`healthz ${res.status}`);
      return (await res.json()) as { status: string };
    },
    retry: false,
  });

  return (
    <main style={{ padding: 32, maxWidth: 720, margin: '0 auto' }}>
      <Title level={2}>{productName} · 运营后台</Title>
      <Paragraph>运营管理后台运行骨架已就绪（T01）。</Paragraph>
      <Paragraph>
        首期商家端 SaaS 日费：<strong>{formatFenAsYuan(SAAS_DAY_FEE_FEN)} 元</strong> / 有效营业日
      </Paragraph>
      <Paragraph>
        服务健康检查：
        {health.isLoading && <Tag>检查中…</Tag>}
        {health.isSuccess && <Tag color="green">{health.data.status}</Tag>}
        {health.isError && <Tag color="default">不可用（后端未启动或未代理）</Tag>}
      </Paragraph>
    </main>
  );
}
