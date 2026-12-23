import { useQuery } from '@tanstack/react-query';
import { apiClient, type MemberGroup } from '../api';
import { pageQuery, readAllPages } from './allPages';
import { groupName } from './policyWords';

const NO_GROUPS: readonly MemberGroup[] = [];

/**
 * Names a member group for the admin screens that list a node's groups. It
 * reads the whole group list under the same query key as the node, member
 * and fair-use pages, so the screens share one read. Until the list loads,
 * if it cannot be read, or for a group it does not have, the group keeps what
 * control sent: the screen never names a group it cannot see.
 */
export function useGroupName(): (idOrCode: string) => string {
  const groupsQuery = useQuery({
    queryKey: ['admin', 'groups'],
    queryFn: () => readAllPages((cursor) => apiClient.listAdminGroups(pageQuery(cursor))),
  });
  const groups = groupsQuery.data?.items ?? NO_GROUPS;
  return (idOrCode: string) => groupName(idOrCode, groups);
}
