import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterContextProvider
} from '@tanstack/react-router'
import { useJavDBStatus } from '@/api/javdb'
import { movieStateKeys } from '@/api/keys'
vi.mock('@/api/javdb', () => ({ useJavDBStatus: vi.fn() }))
vi.mock('@/features/movie-detail/magnets', () => ({ MovieMagnets: vi.fn(() => null) }))
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, expect, test, vi } from 'vitest'

import { useRecordMovieView } from '@/api/browse-history'
import { imageURL } from '@/api/client'
import { useDiscoverMagnets, useDiscoverMovie } from '@/api/discover'
import { libraryKeys, useLibraryMovie, type LibraryMovieDetail } from '@/api/library'
import { MovieDetailContent } from '@/features/movie-detail/content'
import { MovieMetadata } from '@/features/movie-detail/metadata'

vi.mock('@/features/library/player-dialog-lazy', () => ({
  usePlayMovie: () => vi.fn(),
  preloadLibraryPlayer: vi.fn()
}))
vi.mock('@/api/discover', () => ({
  useDiscoverMovie: vi.fn(),
  useDiscoverMagnets: vi.fn()
}))
vi.mock('@/api/browse-history', () => ({ useRecordMovieView: vi.fn() }))
vi.mock('@/api/library', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api/library')>()),
  useLibraryMovie: vi.fn()
}))
vi.mock('@/api/movie-extras', () => ({
  requestJavLibraryVerification: vi.fn(),
  useJavLibraryRating: () => ({ isPending: true }),
  useMovieComments: () => ({ isPending: true })
}))

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(useJavDBStatus, { partial: true }).mockReturnValue({ isPending: true })
  vi.mocked(useDiscoverMovie).mockReturnValue({ isPending: true } as ReturnType<
    typeof useDiscoverMovie
  >)
})

test('saved library metadata renders without a JavDB identity or lookup', () => {
  vi.mocked(useLibraryMovie, { partial: true }).mockReturnValue({
    data: {
      library_id: 42,
      id: '',
      code: 'ABP-123',
      title: 'Saved title',
      origin_title: '',
      cover: '',
      thumbnail: '',
      release_date: '2026-01-01',
      duration: 120,
      rating: 4.2,
      rating_source: 'fanza',
      rating_max: 5,
      actors: [
        {
          provider: 'fanza',
          id: 'actor',
          name: 'Saved actor',
          gender: 'female',
          avatar: ''
        }
      ],
      tags: [{ provider: 'fanza', id: 'genre', name: 'Saved tag', category_id: '' }],
      preview_images: [],
      preview_video: '',
      magnets_count: 0,
      has_subtitle: true,
      has_cracked: true,
      has_preview: false,
      actor_movies: [],
      related_movies: [],
      scrape_status: 'done',
      zone: 'censored'
    } satisfies LibraryMovieDetail,
    isPending: false
  })
  const client = new QueryClient()
  client.setQueryData(
    [...libraryKeys.detail(42), 'subtitles'],
    [
      {
        id: 7,
        name: 'ABP-123.mp4',
        can_download: true,
        hard_subtitled: false,
        tracks: [
          {
            id: 'track',
            name: 'ABP-123.zh-CN.srt',
            language: 'zh-CN',
            format: 'srt',
            source: 'local'
          }
        ]
      },
      { id: 8, name: 'ABP-123-CD1.mp4', can_download: false, hard_subtitled: false, tracks: [] }
    ]
  )
  const html = renderToStaticMarkup(
    <QueryClientProvider client={client}>
      <MovieDetailContent movie={{ libraryId: 42, code: 'ABP-123' }} />
    </QueryClientProvider>
  )
  expect(useLibraryMovie).toHaveBeenCalledWith(42)
  expect(useDiscoverMovie).not.toHaveBeenCalled()
  expect(useDiscoverMagnets).toHaveBeenCalledWith('ABP-123', 'ABP-123', undefined)
  expect(html).toContain('>播放</button>')
  expect(html).toContain('中文')
  expect(html).toContain('无码')
  expect(useRecordMovieView).not.toHaveBeenCalled()
  expect(html).toContain('Saved title')
  expect(html).toContain('Saved actor')
  expect(html).toContain('>含字幕</span>')
  expect(html).toContain('ABP-123.zh-CN.srt')
  expect(html).toContain('简体中文')
  expect(html).toContain('删除字幕 ABP-123.zh-CN.srt')
  expect(html.match(/补充下载/g)).toHaveLength(1)
  expect(html.match(/添加字幕/g)).toHaveLength(2)
  expect(html).toContain('FANZA 评分')
  expect(html).not.toContain('JavDB 评分')
  expect(html).not.toContain('href=')
})

test('library preview URLs keep their own provider route and revision', () => {
  const url = '/api/library/movies/42/previews/0?v=123456'
  expect(imageURL(url)).toBe(url)
  expect(imageURL('/api/image?t=payload.signature', 320)).toBe(
    '/api/image?t=payload.signature&w=320'
  )
  expect(imageURL('https://image.example/preview.jpg')).toBe('https://image.example/preview.jpg')
  expect(imageURL('/api/library/movies/42/previews/0/../../other')).not.toContain('/api/image?')
})

test.each([
  ['female', ' text-red-700 dark:text-red-400'],
  ['male', ' text-blue-700 dark:text-blue-400'],
  ['unknown', ''],
  [undefined, '']
])('actor names use the expected color for gender %s', (gender, color) => {
  const html = renderToStaticMarkup(
    <MovieMetadata movie={{ actors: [{ name: 'Actor', gender }], tags: [] }} />
  )
  expect(html).toContain(
    `class="inline-flex max-w-full items-center gap-3${color}"><span class="max-w-full break-words">Actor`
  )
})

test.each([true, false])('metadata search links with authenticated=%s', authenticated => {
  vi.mocked(useJavDBStatus, { partial: true }).mockReturnValue({
    isSuccess: true,
    data: { configured: true, authenticated }
  })
  const router = createRouter({ routeTree: createRootRoute(), history: createMemoryHistory() })
  const movie = {
    maker: { name: 'Maker' },
    series: { provider: 'javbus', name: 'Series & Co' },
    actors: [{ name: '演员甲' }, { name: '演员乙' }],
    director: { name: 'Director' },
    tags: [{ provider: 'avwho', name: 'ドラマ' }]
  }
  const html = renderToStaticMarkup(
    <RouterContextProvider router={router}>
      <MovieMetadata movie={movie} />
    </RouterContextProvider>
  )
  const links = Array.from(html.matchAll(/href="([^"]+)"/g), match => {
    const url = new URL(match[1] ?? '', 'http://localhost')
    expect(url.pathname).toBe('/search')
    return url.searchParams.get('q')
  })
  expect(links).toEqual(authenticated ? ['Series & Co', '演员甲', '演员乙', 'ドラマ'] : [])
  expect(html).toContain('Maker')
  expect(html).toContain('Director')
})

test('library magnets wait for the saved detail instead of using a stale target code', () => {
  vi.mocked(useLibraryMovie, { partial: true }).mockReturnValue({ isPending: true })
  renderToStaticMarkup(<MovieDetailContent movie={{ libraryId: 42, code: 'ABP-123' }} />)
  expect(useLibraryMovie).toHaveBeenCalledWith(42)
  expect(useDiscoverMagnets).not.toHaveBeenCalled()
})

test('known identities open details by id', () => {
  renderToStaticMarkup(<MovieDetailContent movie={{ id: 'catalogue-movie' }} />)
  expect(useDiscoverMovie).toHaveBeenCalledWith('catalogue-movie', undefined, undefined)
})

test('code targets wait for the detail to resolve a JavDB id before fetching magnets', () => {
  renderToStaticMarkup(<MovieDetailContent movie={{ code: 'ABP-123' }} />)
  expect(useDiscoverMovie).toHaveBeenCalledWith('ABP-123', 'ABP-123', undefined)
  expect(useDiscoverMagnets).toHaveBeenCalledWith('', undefined, undefined)
  expect(useRecordMovieView).toHaveBeenCalledWith('ABP-123')
})

test('identified targets forward the known JavDB id to the magnet lookup', () => {
  renderToStaticMarkup(
    <MovieDetailContent movie={{ id: 'catalogue-movie', code: 'ABP-123', javdbId: 'JAVDB-1' }} />
  )
  expect(useDiscoverMovie).toHaveBeenCalledWith('catalogue-movie', 'ABP-123', 'JAVDB-1')
  expect(useDiscoverMagnets).toHaveBeenCalledWith('ABP-123', 'ABP-123', 'JAVDB-1')
})

test.each([undefined, 'found'])(
  'loaded details forward the resolved id during refresh (%s)',
  id => {
    vi.mocked(useDiscoverMovie, { partial: true }).mockReturnValue({
      data: {
        id: 'ABP-123',
        code: 'ABP-123',
        title: 'Title',
        origin_title: '',
        cover: '',
        thumbnail: '',
        release_date: '',
        release_status: 'unknown',
        duration: 0,
        rating: 0,
        preview_video: '',
        magnets_count: 0,
        has_subtitle: false,
        has_preview: false,
        zone: 'unknown',
        actors: [],
        tags: [],
        preview_images: [],
        actor_movies: [],
        related_movies: [],
        sources: id ? [{ provider: 'javdb', id }] : []
      },
      isFetching: true,
      isPending: false
    })
    vi.mocked(useDiscoverMagnets, { partial: true }).mockReturnValue({ isPending: true })
    const client = new QueryClient()
    const renderDetail = () =>
      renderToStaticMarkup(
        <QueryClientProvider client={client}>
          <MovieDetailContent movie={{ code: 'ABP-123' }} />
        </QueryClientProvider>
      )
    expect(renderDetail()).not.toContain('>播放</button>')
    client.setQueryData(movieStateKeys.movie('ABP-123'), { state: 'in_library', library_id: 42 })
    const html = renderDetail()
    expect(html).toContain('已入库')
    expect(html).toContain('>播放</button>')
    expect(useDiscoverMagnets).toHaveBeenCalledWith('ABP-123', 'ABP-123', id)
  }
)
