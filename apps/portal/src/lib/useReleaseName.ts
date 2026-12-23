import { useQuery } from '@tanstack/react-query';
import { apiClient, type Release } from '../api';
import { pageQuery, readAllPages } from './allPages';
import { releaseName } from './policyWords';

const NO_RELEASES: readonly Release[] = [];

/**
 * Names a release ID by its version for the admin screens that show a node's
 * or an update target's releases. It reads the whole release list under the
 * same query key as the fleet update and DNS pages, so the screens share one
 * read. Until the list loads, if it cannot be read, or for a release it does
 * not have, the release keeps its ID: the screen never names a version it
 * cannot see.
 */
export function useReleaseName(): (id: string) => string {
  const releasesQuery = useQuery({
    queryKey: ['admin', 'releases'],
    queryFn: () => readAllPages((cursor) => apiClient.listReleases(pageQuery(cursor))),
  });
  const releases = releasesQuery.data?.items ?? NO_RELEASES;
  return (id: string) => releaseName(id, releases);
}
