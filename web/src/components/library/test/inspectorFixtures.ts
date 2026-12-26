import type * as api from '@/api/library'

export function movieDetail(
  id: number,
  warning = "",
): Awaited<ReturnType<typeof api.mediaDetail>> {
  return {
    item: {
      id,
      sourceId: 1,
      relativePath: `Movie${id}.mkv`,
      titleHint: `Movie ${id}`,
      yearHint: 2022,
      fileSize: 1,
      modifiedAt: "",
      sidecars: [],
      posterUrl: `/poster/${id}`,
    },
    metadata: {
      mediaItemId: id,
      provider: "",
      providerId: "",
      title: "",
      originalTitle: "",
      year: null,
      overview: "",
      runtimeMinutes: null,
      genres: [],
      posterUrl: "",
      backdropUrl: "",
      directors: [],
      writers: [],
      studios: [],
      cast: [],
      lockedFields: [],
      rating: null,
      votes: null,
      contentRating: "",
    },
    metadataOrigin: "empty",
    metadataWarning: warning,
    writable: true,
  };
}

export const showDetail: api.TVShowDetail = {
  show: { id: 1, sourceId: 1, relativePath: 'Synthetic', titleHint: 'Saved show', yearHint: null, episodeCount: 1, seasonCount: 1 },
  episodes: [{ id: 3, sourceId: 1, titleHint: 'Episode', yearHint: null, modifiedAt: '', seasonNumber: 0, episodeStart: 1, episodeEnd: 1, relativePath: 'Synthetic/S00E01.mkv', fileSize: 1, sidecars: [] }],
  artwork: [], writable: true, metadataOrigin: 'draft',
  metadata: { showId: 1, provider: 'tmdb', providerId: '42', title: 'Saved show', originalTitle: '', year: null, overview: '', genres: [], posterUrl: '', backdropUrl: '', rating: null, votes: null, status: '', network: '', cast: [], episodes: [] },
}
