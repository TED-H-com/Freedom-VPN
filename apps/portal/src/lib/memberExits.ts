import { useQuery } from '@tanstack/react-query';
import { apiClient } from '../api';
import { useSession } from '../context/SessionContext';
import { useI18n } from '../i18n';
import { pageQuery, readAllPages } from './allPages';

// Control lists a published exit even when the operator gave it no name or
// no region, so the page says so in words rather than leaving a blank cell.
export function given(value: string): string | null {
  return value.trim() === '' ? null : value;
}

export function useMemberExits() {
  const { locale } = useI18n();
  const { persona } = useSession();

  const exitsQuery = useQuery({
    queryKey: ['member', 'exits', persona],
    queryFn: () => readAllPages((cursor) => apiClient.listMemberExits(pageQuery(cursor))),
  });

  // Control pages by ID. Sort the collected rows without reordering the query cache.
  const { compare } = new Intl.Collator(locale);
  const items = [...(exitsQuery.data?.items ?? [])].sort((a, b) => {
    const regionA = given(a.region);
    const regionB = given(b.region);
    if (regionA === null && regionB !== null) return 1;
    if (regionB === null && regionA !== null) return -1;
    return (
      compare(regionA ?? '', regionB ?? '') ||
      compare(a.display_name, b.display_name) ||
      compare(a.exit_id, b.exit_id)
    );
  });

  return { exitsQuery, items };
}
