import { nextTick } from 'vue'
import { expect, it } from 'vitest'
import { movieSorts, showSorts, useCatalogSort } from './catalogSort'

it('restores the selected movie and show orders independently', async () => {
  const movies = useCatalogSort('movies', movieSorts)
  const shows = useCatalogSort('shows', showSorts)
  movies.value = 'addedOldest'
  shows.value = 'latestUpdate'
  await nextTick()
  expect(useCatalogSort('movies', movieSorts).value).toBe('addedOldest')
  expect(useCatalogSort('shows', showSorts).value).toBe('latestUpdate')
  localStorage.clear()
})
