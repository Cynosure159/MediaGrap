import { shallowRef, watch } from 'vue'

export const movieSorts = ['title', 'year', 'size', 'addedNewest', 'addedOldest'] as const
export const showSorts = ['title', 'year', 'seasons', 'addedNewest', 'addedOldest', 'latestUpdate'] as const

export function savedSort<T extends string>(catalog: string, choices: readonly T[]): T {
  const value = localStorage.getItem(`mediagrap.sort.${catalog}`)
  return choices.find(choice => choice === value) ?? choices[0]!
}

export function useCatalogSort<T extends string>(catalog: string, choices: readonly T[]) {
  const sort = shallowRef<T>(savedSort(catalog, choices))
  watch(sort, value => localStorage.setItem(`mediagrap.sort.${catalog}`, value))
  return sort
}
