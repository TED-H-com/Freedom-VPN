import React from 'react';
import { Navigate, Outlet, Route, Routes, useLocation } from 'react-router-dom';
import { ErrorBoundary } from './components/common/ErrorBoundary';
import { AppLayout } from './components/layout/AppLayout';
import { RoleGuard, SessionCheckInProgress } from './components/layout/RoleGuard';
import { useI18n } from './i18n';
import { pageTitleKey } from './lib/pageTitles';
import { useSession } from './context/SessionContext';
import { NotFoundPage } from './pages/common/NotFoundPage';
import { SignInProblemPage } from './pages/common/SignInProblemPage';
import { MemberBillingPage } from './pages/member/MemberBillingPage';
import { MemberDevicesPage } from './pages/member/MemberDevicesPage';
import { MemberDnsProtectionPage } from './pages/member/MemberDnsProtectionPage';
import { MemberExitsPage } from './pages/member/MemberExitsPage';
import { MemberGettingStartedPage } from './pages/member/MemberGettingStartedPage';
import { MemberServicePage } from './pages/member/MemberServicePage';
import { MemberUsagePage } from './pages/member/MemberUsagePage';

const AdminRoutes = React.lazy(() => import('./AdminRoutes'));

// The start address waits for the sign-in check, so a member is never sent to
// the administrator pages while it runs. A signed-in administrator goes to the
// administrator pages; everyone else goes to the member pages, where signing in
// asks for a member session. Administrators sign in from /admin.
function RootRedirect(): React.ReactElement {
  const { session, isLoading } = useSession();
  if (isLoading) {
    return <SessionCheckInProgress />;
  }
  if (session?.authenticated && session.role === 'admin') {
    return <Navigate to="/admin" replace />;
  }
  return <Navigate to="/member" replace />;
}

function AdminArea(): React.ReactElement {
  const { t } = useI18n();
  const { pathname } = useLocation();
  // The shell knows all page addresses, even before it loads the admin chunk.
  // A missing page should never prompt someone to sign in.
  if (pageTitleKey(pathname) === 'notFound.title') {
    return <NotFoundPage />;
  }
  return (
    <RoleGuard requiredRole="admin">
      <React.Suspense fallback={<p role="status">{t('admin.loading')}</p>}>
        <AdminRoutes />
      </React.Suspense>
    </RoleGuard>
  );
}

export function AppRoutes(): React.ReactElement {
  return (
    <ErrorBoundary>
      <Routes>
        <Route element={<AppLayout />}>
          <Route index element={<RootRedirect />} />
          {/* Control sends a browser here when it refuses a sign-in; no sign-in is needed to read it. */}
          <Route path="sign-in-problem" element={<SignInProblemPage />} />

          <Route path="admin/*" element={<AdminArea />} />
          <Route
            element={
              <RoleGuard requiredRole="member">
                <Outlet />
              </RoleGuard>
            }
          >
            <Route path="member" element={<MemberServicePage />} />
            <Route path="member/service" element={<MemberServicePage />} />
            <Route path="member/getting-started" element={<MemberGettingStartedPage />} />
            <Route path="member/exits" element={<MemberExitsPage />} />
            <Route path="member/devices" element={<MemberDevicesPage />} />
            <Route path="member/usage" element={<MemberUsagePage />} />
            <Route path="member/billing" element={<MemberBillingPage />} />
            <Route path="member/dns-protection" element={<MemberDnsProtectionPage />} />
          </Route>
          <Route path="*" element={<NotFoundPage />} />
        </Route>
      </Routes>
    </ErrorBoundary>
  );
}
