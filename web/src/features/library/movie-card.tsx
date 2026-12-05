import { PlayIcon } from 'lucide-react'

import { MovieCard, MovieCoverCaption, MovieRatingPill } from '@/components/movie'
import { LibraryMovieBadges } from '@/components/movie/movie-badges'
import { Badge } from '@/components/ui/badge'
import { ContextMenu, ContextMenuTrigger } from '@/components/ui/context-menu'
import { LibraryVersionBadge } from '@/components/movie/library-version-badge'
import { MovieDetailTrigger } from '@/features/movie-detail/detail-trigger'
import { LibraryMovieActions } from './movie-actions'
import { preloadLibraryPlayer } from './player-dialog-lazy'

/** The fields the library card actually renders; kept narrow so callers pass
 * only what the card needs (e.g. a history item) without fabricating a movie. */
export type LibraryMovieCardData = {
  id: number
  code: string
  javdb_id?: string
  title: string
  cover?: string
  rating: number
  actors: Array<{ name: string }>
  source?: string
  has_subtitle?: boolean
  has_uncensored?: boolean
  has_cracked?: boolean
  finished?: boolean
}

export function LibraryMovieCard({
  movie,
  onPlay,
  progress
}: {
  movie: LibraryMovieCardData
  onPlay?: () => void
  progress?: number
}) {
  const title = movie.title || movie.code
  const actors = movie.actors
    .map(actor => actor.name)
    .filter(Boolean)
    .join(' / ')

  return (
    <ContextMenu>
      <ContextMenuTrigger className="block h-full min-w-0">
        <MovieDetailTrigger
          movie={{ libraryId: movie.id }}
          className="group relative block h-full min-w-0 rounded-2xl outline-ring"
          onMouseEnter={onPlay ? preloadLibraryPlayer : undefined}
          onFocus={onPlay ? preloadLibraryPlayer : undefined}
          onClick={event => {
            if (onPlay) {
              event.preventDefault()
              onPlay()
            }
          }}
        >
          <MovieCard
            movie={movie}
            state={
              <>
                <LibraryMovieBadges movie={movie} />
                {movie.finished ? <Badge variant="success">已看完</Badge> : null}
              </>
            }
            coverOverlay={
              <>
                <LibraryVersionBadge id={movie.id} />
                <MovieRatingPill rating={movie.rating} />
                <MovieCoverCaption title={title} subtitle={actors || 'N/A'}>
                  {progress !== undefined ? (
                    <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-white/25">
                      <div
                        className="h-full bg-success"
                        style={{ width: `${Math.max(0, Math.min(100, progress))}%` }}
                      />
                    </div>
                  ) : null}
                </MovieCoverCaption>
              </>
            }
          />
          <span className="pointer-events-none absolute inset-0 grid place-items-center opacity-0 transition-opacity group-hover:opacity-100">
            <span className="grid size-12 place-items-center rounded-full bg-black/80 text-white">
              <PlayIcon className="size-6 fill-current" />
            </span>
          </span>
        </MovieDetailTrigger>
      </ContextMenuTrigger>
      <LibraryMovieActions movie={movie} />
    </ContextMenu>
  )
}
