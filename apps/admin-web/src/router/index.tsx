import { Navigate, Route, Routes } from 'react-router-dom';
import HomePage from '@/pages/Home';

/** 路由骨架：后续任务按权限与模块在此扩展。 */
export default function AppRoutes() {
  return (
    <Routes>
      <Route path="/" element={<HomePage />} />
      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}
