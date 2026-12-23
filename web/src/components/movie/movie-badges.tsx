import type { DiscoverMovie } from '@/api/discover'
import { useIsMovieViewed } from '@/api/browse-history'
import type { MovieIdentity, MovieState } from '@/api/movie-states'
import { useMovieState } from '@/api/movie-states'
import { Badge } from '@/components/ui/badge'
import { isPanProvider, providerLabel } from '@/lib/source'
import { isSubtitleLocalizationTag } from '@/lib/subtitle-tags'

export function MovieSubtitleBadge({
  movie,
  label = '字幕'
}: {
  movie: { has_subtitle?: boolean; tags: readonly { name: string; name_zht?: string }[] }
  label?: string
}) {
  return movie.has_subtitle || movie.tags?.some(isSubtitleLocalizationTag) ? (
    <Badge variant="outline">{label}</Badge>
  ) : null
}

export function MovieResourceBadges({
  movie,
  subtitleLabel
}: {
  movie: DiscoverMovie
  subtitleLabel?: string
}) {
  return (
    <>
      <MovieSubtitleBadge movie={movie} label={subtitleLabel} />
      {movie.has_preview ? <Badge variant="outline">有预览</Badge> : null}
      {movie.magnets_count > 0 ? <Badge variant="outline">含磁力</Badge> : null}
      {movie.release_status === 'upcoming' ? <Badge variant="outline">即将发行</Badge> : null}
    </>
  )
}

export function MovieStateBadge({
  movie,
  hideViewed
}: {
  movie: MovieIdentity
  hideViewed?: boolean
}) {
  const { state, isPlaceholderData } = useMovieState(movie)

  if (state && state !== 'not_in_library') return <MovieAdmissionBadge state={state} />
  if (hideViewed || isPlaceholderData || !movie.id.trim()) return null
  return <ViewedBadge id={movie.id} />
}

export function MovieAdmissionBadge({ state }: { state?: MovieState }) {
  if (state === 'in_library') {
    return <Badge variant="library">已入库</Badge>
  }
  if (state === 'saving') {
    return <Badge variant="downloading">下载中</Badge>
  }
  if (state === 'processing') {
    return <Badge variant="frosted">入库处理中</Badge>
  }
  return null
}

function ViewedBadge({ id }: { id: string }) {
  const viewed = useIsMovieViewed(id)
  return viewed ? <Badge variant="success">已浏览</Badge> : null
}

type MovieQuality = {
  has_subtitle?: boolean
  has_uncensored?: boolean
  has_cracked?: boolean
}

export function MovieQualityBadges({
  movie,
  variant = 'frosted'
}: {
  movie: MovieQuality
  variant?: 'frosted' | 'outline'
}) {
  return (
    <>
      {movie.has_subtitle ? <Badge variant={variant}>中文</Badge> : null}
      {movie.has_uncensored || movie.has_cracked ? <Badge variant={variant}>无码</Badge> : null}
    </>
  )
}

/** Source and quality badges shared by the library card and the player info. */
export function LibraryMovieBadges({
  movie
}: {
  movie: MovieQuality & {
    source?: string
    file_sources?: string[]
  }
}) {
  const providers = Array.from(
    new Set(movie.file_sources?.length ? movie.file_sources : movie.source ? [movie.source] : [])
  ).filter(isPanProvider)
  return (
    <>
      {providers.map(provider => (
        <Badge key={provider} variant="frosted">
          {providerLabel(provider)}
        </Badge>
      ))}
      <MovieQualityBadges movie={movie} />
    </>
  )
}
