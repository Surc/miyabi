import { PlayIcon } from 'lucide-react'
import { memo, useState } from 'react'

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
  file_sources?: string[]
  has_subtitle?: boolean
  has_uncensored?: boolean
  has_cracked?: boolean
  finished?: boolean
}

export const EMPTY_MOVIES: LibraryMovieCardData[] = []

export function LibraryMovieCardView({
  movie,
  onPlay,
  progress
}: {
  movie: LibraryMovieCardData
  onPlay?: (movieID: number) => void
  progress?: number
}) {
  const [menu, setMenu] = useState<'open' | 'closed' | null>(null)
  const title = movie.title || movie.code
  const actors = movie.actors
    .map(actor => actor.name)
    .filter(Boolean)
    .join(' / ')

  return (
    <ContextMenu
      onOpenChange={open => {
        if (open) setMenu('open')
      }}
      onOpenChangeComplete={open => {
        if (!open) setMenu('closed')
      }}
    >
      <ContextMenuTrigger className="block h-full min-w-0">
        <MovieDetailTrigger
          movie={{ libraryId: movie.id, code: movie.code }}
          className="group relative block h-full min-w-0 rounded-2xl outline-ring"
          onMouseEnter={onPlay ? preloadLibraryPlayer : undefined}
          onFocus={onPlay ? preloadLibraryPlayer : undefined}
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
                    <div className="mt-1.5 h-1 overflow-hidden rounded-full bg-cover-track">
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
          {onPlay && (
            <button
              type="button"
              aria-label="播放"
              onClick={event => {
                event.stopPropagation()
                onPlay(movie.id)
              }}
              className="absolute top-1/2 left-1/2 grid size-12 -translate-x-1/2 -translate-y-1/2 place-items-center rounded-full bg-cover-play text-cover-play-foreground opacity-100 transition-opacity group-hover:pointer-events-auto group-hover:opacity-100 focus-visible:pointer-events-auto focus-visible:opacity-100 pointer-fine:pointer-events-none pointer-fine:opacity-0"
            >
              <PlayIcon className="size-6 fill-current" />
            </button>
          )}
        </MovieDetailTrigger>
      </ContextMenuTrigger>
      {menu && (
        <LibraryMovieActions
          key={movie.id}
          movie={movie}
          menuOpen={menu === 'open'}
          onIdle={() => setMenu(null)}
        />
      )}
    </ContextMenu>
  )
}

export const LibraryMovieCard = memo(LibraryMovieCardView)
