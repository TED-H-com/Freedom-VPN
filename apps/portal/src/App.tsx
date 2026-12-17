import React from 'react';
import { Navigate, Route, Routes } from 'react-router-dom';
import { ErrorBoundary } from './components/common/ErrorBoundary';
import { AppLayout } from './components/layout/AppLayout';
import { RoleGuard, SessionCheckInProgress } from './components/layout/RoleGuard';
import { useSession } from './context/SessionContext';
import { NotFoundPage } from './pages/common/NotFoundPage';
import { SignInProblemPage } from './pages/common/SignInProblemPage';
import { AdminAddNodePage } from './pages/admin/AdminAddNodePage';
import { AdminAuditPage } from './pages/admin/AdminAuditPage';
import { AdminDevicesListPage } from './pages/admin/AdminDevicesListPage';
import { AdminDnsPolicyPage } from './pages/admin/AdminDnsPolicyPage';
import { AdminEnrollmentDetailPage } from './pages/admin/AdminEnrollmentDetailPage';
import { AdminFleetUpdatesPage } from './pages/admin/AdminFleetUpdatesPage';
import { AdminFupPolicyPage } from './pages/admin/AdminFupPolicyPage';
import { AdminGroupsPage } from './pages/admin/AdminGroupsPage';
import { AdminMemberDetailPage } from './pages/admin/AdminMemberDetailPage';
import { AdminMembersListPage } from './pages/admin/AdminMembersListPage';
import { AdminNodeDetailPage } from './pages/admin/AdminNodeDetailPage';
import { AdminNodesListPage } from './pages/admin/AdminNodesListPage';
import { AdminOverviewPage } from './pages/admin/AdminOverviewPage';
import { AdminSettingsPage } from './pages/admin/AdminSettingsPage';
import { MemberBillingPage } from './pages/member/MemberBillingPage';
import { MemberDevicesPage } from './pages/member/MemberDevicesPage';
import { MemberDnsProtectionPage } from './pages/member/MemberDnsProtectionPage';
import { MemberExitsPage } from './pages/member/MemberExitsPage';
import { MemberGettingStartedPage } from './pages/member/MemberGettingStartedPage';
import { MemberServicePage } from './pages/member/MemberServicePage';
import { MemberUsagePage } from './pages/member/MemberUsagePage';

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

export function AppRoutes(): React.ReactElement {
  return (
    <ErrorBoundary>
      <Routes>
        <Route element={<AppLayout />}>
          <Route index element={<RootRedirect />} />
          {/* Control sends a browser here when it refuses a sign-in; no sign-in is needed to read it. */}
          <Route path="sign-in-problem" element={<SignInProblemPage />} />

          {/* Admin routes guarded by RoleGuard */}
          <Route
            path="admin"
            element={
              <RoleGuard requiredRole="admin">
                <AdminOverviewPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/overview"
            element={
              <RoleGuard requiredRole="admin">
                <AdminOverviewPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/nodes"
            element={
              <RoleGuard requiredRole="admin">
                <AdminNodesListPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/groups"
            element={
              <RoleGuard requiredRole="admin">
                <AdminGroupsPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/nodes/new"
            element={
              <RoleGuard requiredRole="admin">
                <AdminAddNodePage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/nodes/:nodeId"
            element={
              <RoleGuard requiredRole="admin">
                <AdminNodeDetailPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/enrollments/:enrollmentId"
            element={
              <RoleGuard requiredRole="admin">
                <AdminEnrollmentDetailPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/updates"
            element={
              <RoleGuard requiredRole="admin">
                <AdminFleetUpdatesPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/members"
            element={
              <RoleGuard requiredRole="admin">
                <AdminMembersListPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/members/:memberId"
            element={
              <RoleGuard requiredRole="admin">
                <AdminMemberDetailPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/devices"
            element={
              <RoleGuard requiredRole="admin">
                <AdminDevicesListPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/policies/fup"
            element={
              <RoleGuard requiredRole="admin">
                <AdminFupPolicyPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/policies/dns"
            element={
              <RoleGuard requiredRole="admin">
                <AdminDnsPolicyPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/audit"
            element={
              <RoleGuard requiredRole="admin">
                <AdminAuditPage />
              </RoleGuard>
            }
          />
          <Route
            path="admin/settings"
            element={
              <RoleGuard requiredRole="admin">
                <AdminSettingsPage />
              </RoleGuard>
            }
          />

          {/* Member routes */}
          <Route
            path="member"
            element={
              <RoleGuard requiredRole="member">
                <MemberServicePage />
              </RoleGuard>
            }
          />
          <Route
            path="member/service"
            element={
              <RoleGuard requiredRole="member">
                <MemberServicePage />
              </RoleGuard>
            }
          />
          <Route
            path="member/getting-started"
            element={
              <RoleGuard requiredRole="member">
                <MemberGettingStartedPage />
              </RoleGuard>
            }
          />
          <Route
            path="member/exits"
            element={
              <RoleGuard requiredRole="member">
                <MemberExitsPage />
              </RoleGuard>
            }
          />
          <Route
            path="member/devices"
            element={
              <RoleGuard requiredRole="member">
                <MemberDevicesPage />
              </RoleGuard>
            }
          />
          <Route
            path="member/usage"
            element={
              <RoleGuard requiredRole="member">
                <MemberUsagePage />
              </RoleGuard>
            }
          />
          <Route
            path="member/billing"
            element={
              <RoleGuard requiredRole="member">
                <MemberBillingPage />
              </RoleGuard>
            }
          />
          <Route
            path="member/dns-protection"
            element={
              <RoleGuard requiredRole="member">
                <MemberDnsProtectionPage />
              </RoleGuard>
            }
          />
          <Route path="*" element={<NotFoundPage />} />
        </Route>
      </Routes>
    </ErrorBoundary>
  );
}
