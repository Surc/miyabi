import { useMutation, useQueryClient } from '@tanstack/react-query'

import { apiPost, describeApiError } from '@/api/client'
import type { DiscoverMovie } from '@/api/discover'
import { javdbSessionKey, javdbSessionPath } from '@/api/javdb-session'
import { InlineError } from '@/components/error-state'
import { Button } from '@/components/ui/button'

export function JavDBSessionSearch({
  query,
  page,
  limit,
  sameCode,
  onResults
}: {
  query: string
  page: number
  limit: number
  sameCode?: boolean
  onResults: (movies: DiscoverMovie[]) => void
}) {
  const client = useQueryClient()
  const search = useMutation({
    retry: false,
    mutationFn: () =>
      apiPost<DiscoverMovie[]>(`${javdbSessionPath}/search`, {
        q: query,
        page,
        limit,
        same_code: sameCode
      }),
    onSettled: () => client.invalidateQueries({ queryKey: javdbSessionKey })
  })
  return (
    <div className="space-y-2">
      {search.isError ? <InlineError>{describeApiError(search.error)}</InlineError> : null}
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={search.isPending}
        onClick={() => search.mutate(undefined, { onSuccess: onResults })}
      >
        {search.isPending ? '正在查询 JavDB…' : '使用 JavDB 登录查询本页'}
      </Button>
    </div>
  )
}
