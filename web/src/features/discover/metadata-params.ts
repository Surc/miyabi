import { MAIN_CATEGORIES, type BrowseMoviesParams } from '@/api/discover'
import type { MetadataSearch } from './metadata-search'

export function metadataBrowseParams(search: MetadataSearch): BrowseMoviesParams {
  const main = MAIN_CATEGORIES.find(value => value === search.main)
  return {
    ...(search.kind === 'tag'
      ? { ...(search.zone ? { zone: search.zone } : {}), tagIds: [search.id] }
      : { entityType: search.kind, entityID: search.id }),
    ...(main ? { main: [main] } : {})
  }
}
