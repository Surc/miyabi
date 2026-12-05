import { useState, type ReactNode } from 'react'
import { LoaderCircleIcon, PauseIcon, PlayIcon, StarIcon } from 'lucide-react'
import type { BrowseMoviesParams, DiscoverMovie } from '@/api/discover'
import {
  browseImage,
  useBrowseRating,
  resetBrowseSessions,
  useCachedJavDBRating
} from '@/api/browse-cache'
import { imageURL } from '@/api/client'
import { MovieCard, MovieGridLayout } from '@/components/movie'
import { MovieCardSkeleton } from '@/components/movie/movie-grid-skeleton'
import { OwnedVersionBadge } from '@/components/movie/library-version-badge'
import { MovieStateBadge } from '@/components/movie/movie-badges'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { EmptyState } from '@/components/empty-state'
import { InlineError } from '@/components/error-state'
import { JavDBSessionSearch } from '@/components/javdb-session-search'
import { ListPagination } from '@/components/list-pagination'
import { MovieDetailTrigger } from '@/features/movie-detail/detail-trigger'
import { isSubtitleLocalizationTag } from '@/lib/subtitle-tags'
import { useBrowsePreloader } from './use-preloader'
import { BrowseCacheSettingsButton } from './cache-settings'
import type { PreloadRow, PreloadState } from './preloader'

// Keep pause/retry available without a separate loading panel or progress area.
export function PreloadActions({
  state,
  pause,
  resume
}: {
  state: PreloadState
  pause: () => void
  resume: () => void
}) {
  if (state.phase === 'complete') return null
  return (
    <Button
      size="sm"
      variant="outline"
      title={state.error}
      onClick={state.phase === 'loading' ? pause : resume}
    >
      {state.phase === 'loading' ? <PauseIcon /> : <PlayIcon />}
      {state.phase === 'loading'
        ? '暂停预加载'
        : state.phase === 'error'
          ? '重试预加载'
          : '继续预加载'}
    </Button>
  )
}
export function ResourceLoadingBadge({ phase }: { phase: PreloadState['phase'] }) {
  return (
    <Badge variant="frosted" role="status">
      {phase === 'loading' ? <LoaderCircleIcon className="animate-spin" /> : null}
      {phase === 'loading'
        ? '加载中'
        : phase === 'error'
          ? '待重试'
          : phase === 'paused'
            ? '已暂停'
            : '待更新'}
    </Badge>
  )
}
function PendingMovieCard() {
  return (
    <div className="relative" aria-busy="true">
      <MovieCardSkeleton />
      <div className="absolute top-2 right-2">
        <ResourceLoadingBadge phase="loading" />
      </div>
    </div>
  )
}
export function CachedBrowseResults({
  params = {},
  query,
  page,
  onPageChange,
  searching = false
}: {
  params?: BrowseMoviesParams
  query?: string
  page: number
  onPageChange: (page: number) => void
  searching?: boolean
}) {
  const [subtitlesOnly, setSubtitlesOnly] = useState(false)
  const [sessionPage, setSessionPage] = useState<{
    query: string
    page: number
    rows: PreloadRow[]
  }>()
  const { state, controller, settings } = useBrowsePreloader(params, query, page, subtitlesOnly)
  const sessionRows =
    !subtitlesOnly && sessionPage?.query === query && sessionPage?.page === page
      ? sessionPage.rows
      : undefined
  const visibleRows = sessionRows ?? state.rows
  const visiblePage = sessionRows ? 1 : page
  const phase = sessionRows ? 'complete' : state.phase
  const hasRows = visibleRows.length > (visiblePage - 1) * 20
  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex gap-2">
          <Button
            size="sm"
            variant={subtitlesOnly ? 'outline' : 'default'}
            onClick={() => {
              setSubtitlesOnly(false)
              onPageChange(1)
            }}
          >
            全部
          </Button>
          <Button
            size="sm"
            variant={subtitlesOnly ? 'default' : 'outline'}
            onClick={() => {
              setSubtitlesOnly(true)
              onPageChange(1)
            }}
          >
            含中文字幕
          </Button>
        </div>
        <div className="flex gap-2">
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              setSessionPage(undefined)
              resetBrowseSessions()
            }}
          >
            刷新列表
          </Button>
          {settings.data && !sessionRows ? (
            <PreloadActions
              state={state}
              pause={() => controller.pause()}
              resume={() => {
                void controller.resume()
              }}
            />
          ) : null}
          <BrowseCacheSettingsButton />
        </div>
      </div>
      {settings.isError ? (
        <InlineError onRetry={() => void settings.refetch()}>预加载设置读取失败</InlineError>
      ) : null}
      {phase === 'error' ? (
        <InlineError>
          {state.error ?? '部分资源读取失败，已有作品仍可浏览，请重试预加载'}
        </InlineError>
      ) : null}
      {phase === 'error' && state.loginRequired && !subtitlesOnly && query ? (
        <JavDBSessionSearch
          key={JSON.stringify([query, page])}
          query={query}
          page={page}
          limit={20}
          onResults={movies =>
            setSessionPage({ query, page, rows: movies.map(movie => ({ movie })) })
          }
        />
      ) : null}
      {hasRows ? (
        <CurrentBrowsePage
          rows={visibleRows}
          page={visiblePage}
          phase={phase}
          fill={!sessionRows && !state.exhausted}
          checkingResources={subtitlesOnly}
          useSearchCover={!!sessionRows}
        />
      ) : phase === 'loading' || settings.isPending ? (
        <CurrentBrowsePage rows={[]} page={1} phase="loading" fill />
      ) : (
        <EmptyState
          title={
            phase === 'complete'
              ? subtitlesOnly
                ? '已加载作品中暂无中文字幕资源'
                : searching
                  ? '没有搜索结果'
                  : '暂无内容'
              : phase === 'error'
                ? '本页尚未加载，请重试预加载'
                : subtitlesOnly
                  ? '等待磁力确认'
                  : '等待作品列表'
          }
        />
      )}
      <ListPagination
        page={page}
        totalPages={Math.max(page, Math.ceil(state.rows.length / 20))}
        hasMore={
          sessionRows
            ? sessionRows.length === 20
            : state.rows.length > page * 20 || !state.exhausted
        }
        disabled={!settings.data || (!hasRows && phase === 'loading')}
        onPageChange={onPageChange}
      />
      {!sessionRows && state.exhausted && phase === 'complete' ? (
        <p className="text-center text-xs text-muted-foreground">
          已到来源末尾，共 {state.rows.length} 部符合条件的作品。
        </p>
      ) : null}
    </div>
  )
}
export function CurrentBrowsePage({
  rows,
  page,
  phase = 'complete',
  fill = false,
  checkingResources = false,
  useSearchCover = false
}: {
  rows: PreloadRow[]
  page: number
  phase?: PreloadState['phase']
  fill?: boolean
  checkingResources?: boolean
  useSearchCover?: boolean
}) {
  const visible = rows.slice((page - 1) * 20, page * 20)
  return (
    <MovieGridLayout>
      {visible.map(row => (
        <CachedMovieCard
          key={row.movie.id}
          row={row}
          resourcePhase={checkingResources ? phase : undefined}
          useSearchCover={useSearchCover}
        />
      ))}
      {fill && phase === 'loading'
        ? Array.from({ length: 20 - visible.length }, (_, index) => (
            <PendingMovieCard key={`pending-${index}`} />
          ))
        : null}
    </MovieGridLayout>
  )
}
function CachedMovieCard({
  row,
  resourcePhase,
  useSearchCover
}: {
  row: PreloadRow
  resourcePhase?: PreloadState['phase']
  useSearchCover: boolean
}) {
  const resource = row.resources
  const movie: DiscoverMovie = row.movie
  const count = resource?.data.magnet_count
  const ready = !!resource && resource.data.complete && !resource.stale
  return (
    <MovieDetailTrigger movie={{ id: movie.id }} className="block rounded-2xl outline-ring">
      <MovieCard
        movie={{
          ...movie,
          cover: movie.cover ? (useSearchCover ? imageURL(movie.cover) : browseImage(movie.id)) : ''
        }}
        description={movie.release_date}
        state={<MovieStateBadge movie={movie} />}
        coverOverlay={
          <>
            <OwnedVersionBadge movie={movie} />
            {!ready && resourcePhase ? (
              <div className="absolute top-2 right-2">
                <ResourceLoadingBadge phase={resourcePhase} />
              </div>
            ) : null}
          </>
        }
      >
        {movie.tags?.some(isSubtitleLocalizationTag) ? (
          <Badge variant="outline">字幕</Badge>
        ) : resource?.data.has_subtitle ? (
          <Badge variant="outline" title={ready ? '磁力包含中文字幕标记' : '来自旧缓存，等待更新'}>
            中文字幕
          </Badge>
        ) : null}
        {resource?.data.has_cracked ? (
          <Badge variant="outline" title="磁力包含破解标记">
            破解
          </Badge>
        ) : null}
        {ready ? <Badge variant="outline">{count ?? 0} 条磁力</Badge> : null}
        <div className="flex w-full flex-wrap gap-x-3 gap-y-1">
          {movie.rating > 0 ? (
            <RatingLabel label={movie.rating_source === 'fanza' ? 'FANZA' : 'JavDB'}>
              {movie.rating.toFixed(1)}/{movie.rating_max || 5}
            </RatingLabel>
          ) : (
            <CachedJavDBCardRating id={movie.id} />
          )}
          {movie.code ? <LibraryCardRating movie={movie} /> : null}
        </div>
      </MovieCard>
    </MovieDetailTrigger>
  )
}
function CachedJavDBCardRating({ id }: { id: string }) {
  const query = useCachedJavDBRating(id)
  const rating = query.data?.data
  return (
    <RatingLabel label={rating?.source === 'fanza' ? 'FANZA' : 'JavDB'}>
      {rating?.found && rating.score !== null ? `${rating.score.toFixed(1)}/${rating.max}` : '—'}
    </RatingLabel>
  )
}

function LibraryCardRating({ movie }: { movie: DiscoverMovie }) {
  const query = useBrowseRating(movie.id, 'javlibrary', true, movie.code)
  const rating = query.data?.data
  return (
    <RatingLabel
      label="JavLibrary"
      title={
        query.data
          ? `${query.data.stale ? '旧缓存，等待更新 · ' : ''}${new Date(query.data.updated_at).toLocaleString()}`
          : query.isError
            ? '评分暂不可用'
            : '正在读取评分'
      }
    >
      {query.isPending ? (
        <LoaderCircleIcon className="size-3 animate-spin" aria-label="JavLibrary 加载中" />
      ) : rating?.found && rating.score !== null ? (
        `${rating.score.toFixed(1)}/${rating.max}`
      ) : query.isError ? (
        '暂不可用'
      ) : (
        '—'
      )}
    </RatingLabel>
  )
}

function RatingLabel({
  label,
  title,
  children
}: {
  label: string
  title?: string
  children: ReactNode
}) {
  return (
    <span className="inline-flex items-center gap-1 text-xs text-muted-foreground" title={title}>
      <StarIcon className="size-3 text-amber-500" />
      {label}
      <strong className="font-medium text-foreground">{children}</strong>
    </span>
  )
}
