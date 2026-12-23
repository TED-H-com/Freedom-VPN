import React from 'react';
import { Route, Routes } from 'react-router-dom';
import admin from 'virtual:portal-admin';
import { RouteTranslations } from './i18n';
import { NotFoundPage } from './pages/common/NotFoundPage';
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

export default function AdminRoutes(): React.ReactElement {
  return (
    <RouteTranslations words={admin}>
      <Routes>
        <Route index element={<AdminOverviewPage />} />
        <Route path="overview" element={<AdminOverviewPage />} />
        <Route path="nodes" element={<AdminNodesListPage />} />
        <Route path="groups" element={<AdminGroupsPage />} />
        <Route path="nodes/new" element={<AdminAddNodePage />} />
        <Route path="nodes/:nodeId" element={<AdminNodeDetailPage />} />
        <Route path="enrollments/:enrollmentId" element={<AdminEnrollmentDetailPage />} />
        <Route path="updates" element={<AdminFleetUpdatesPage />} />
        <Route path="members" element={<AdminMembersListPage />} />
        <Route path="members/:memberId" element={<AdminMemberDetailPage />} />
        <Route path="devices" element={<AdminDevicesListPage />} />
        <Route path="policies/fup" element={<AdminFupPolicyPage />} />
        <Route path="policies/dns" element={<AdminDnsPolicyPage />} />
        <Route path="audit" element={<AdminAuditPage />} />
        <Route path="settings" element={<AdminSettingsPage />} />
        <Route path="*" element={<NotFoundPage />} />
      </Routes>
    </RouteTranslations>
  );
}
