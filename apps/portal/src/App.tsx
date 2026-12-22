import React from 'react';
import { Navigate, Outlet, Route, Routes } from 'react-router-dom';
import { ErrorBoundary } from './components/common/ErrorBoundary';
import { AppLayout } from './components/layout/AppLayout';
import { RoleGuard } from './components/layout/RoleGuard';
import { useI18n } from './i18n';
import { useSession } from './context/SessionContext';
import { MemberBillingPage } from './pages/member/MemberBillingPage';
import { MemberDevicesPage } from './pages/member/MemberDevicesPage';
import { MemberDnsProtectionPage } from './pages/member/MemberDnsProtectionPage';
import { MemberExitsPage } from './pages/member/MemberExitsPage';
import { MemberGettingStartedPage } from './pages/member/MemberGettingStartedPage';
import { MemberServicePage } from './pages/member/MemberServicePage';
import { MemberUsagePage } from './pages/member/MemberUsagePage';

const AdminRoutes = React.lazy(() => import('./AdminRoutes'));

function RootRedirect(): React.ReactElement {
  const { session } = useSession();
  if (session?.role === 'member') {
    return <Navigate to="/member" replace />;
  }
  return <Navigate to="/admin" replace />;
}

export function AppRoutes(): React.ReactElement {
  const { t } = useI18n();
  return (
    <ErrorBoundary>
      <Routes>
        <Route element={<AppLayout />}>
          <Route index element={<RootRedirect />} />

          <Route
            path="admin/*"
            element={
              <RoleGuard requiredRole="admin">
                <React.Suspense fallback={<p role="status">{t('admin.loading')}</p>}>
                  <AdminRoutes />
                </React.Suspense>
              </RoleGuard>
            }
          />
          <Route
            path="member"
            element={
              <RoleGuard requiredRole="member">
                <Outlet />
              </RoleGuard>
            }
          >
            <Route index element={<MemberServicePage />} />
            <Route path="service" element={<MemberServicePage />} />
            <Route path="getting-started" element={<MemberGettingStartedPage />} />
            <Route path="exits" element={<MemberExitsPage />} />
            <Route path="devices" element={<MemberDevicesPage />} />
            <Route path="usage" element={<MemberUsagePage />} />
            <Route path="billing" element={<MemberBillingPage />} />
            <Route path="dns-protection" element={<MemberDnsProtectionPage />} />
          </Route>
        </Route>
      </Routes>
    </ErrorBoundary>
  );
}
