import { defineComponent, nextTick, ref } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createMemoryHistory, createRouter } from 'vue-router'
import { describe, expect, it, vi } from 'vitest'
import { useDraftGuard, type DraftGuardInspector } from './useDraftGuard'

async function setupGuard(inspector: DraftGuardInspector | null) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [{ path: '/movies', component: { template: '<div />' } }, { path: '/shows', component: { template: '<div />' } }],
  })
  const current = ref<DraftGuardInspector | null>(null)
  const host = defineComponent({
    setup() {
      return useDraftGuard(() => current.value)
    },
    template: '<div />',
  })
  const wrapper = mount(host, { global: { plugins: [router] } })
  await router.push('/movies')
  await router.isReady()
  current.value = inspector
  return { router, wrapper, current }
}

describe('useDraftGuard', () => {
  it.each([
    ['/movies?movie=1', '/movies?movie=2&q=North'],
    ['/movies?movie=1', '/movies?q=North'],
    ['/movies?movie=1', '/movies?movie=1&tab=nfo'],
    ['/shows?show=1&season=0&episode=7', '/shows?show=1&season=0&episode=8&q=North'],
  ])('allows catalog changes on %s and guards navigation to %s', async (selection, target) => {
    const { router, wrapper, current } = await setupGuard(null)
    await router.push(selection)
    const save = vi.fn(async () => true)
    const discard = vi.fn()
    current.value = { isDraftDirty: () => true, saveDraftToLibrary: save, discardDraft: discard }

    const filter = selection.startsWith('/movies') ? 'poster_missing' : 'multi_season'
    for (const params of ['&q=North', '&q=North&filter=' + filter + '&sort=year', '']) {
      const navigation = router.push(selection + params)
      await flushPromises()
      expect(wrapper.vm.dialogOpen).toBe(false)
      await navigation
      expect(router.currentRoute.value.fullPath).toBe(selection + params)
    }

    const navigation = router.push(target)
    await flushPromises()
    expect(wrapper.vm.dialogOpen).toBe(true)
    await wrapper.vm.choose('continue')
    await navigation
    expect(router.currentRoute.value.fullPath).toBe(selection)
    expect(save).not.toHaveBeenCalled()
    expect(discard).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('keeps the current route while the user chooses how to handle a draft', async () => {
    const save = vi.fn(async () => true)
    const state = await setupGuard({ isDraftDirty: () => true, saveDraftToLibrary: save, discardDraft: vi.fn() })
    const nav = state.router.push('/shows')
    await new Promise(resolve => setTimeout(resolve, 10))
    await nextTick()
    expect(state.wrapper.vm.dialogOpen).toBe(true)
    expect(state.router.currentRoute.value.path).toBe('/movies')
    await state.wrapper.vm.choose('continue')
    await nav
    expect(state.router.currentRoute.value.path).toBe('/movies')
    state.wrapper.unmount()
  })

  it('saves a draft to the library before continuing navigation', async () => {
    const save = vi.fn(async () => true)
    const state = await setupGuard({ isDraftDirty: () => true, saveDraftToLibrary: save, discardDraft: vi.fn() })
    const nav = state.router.push('/shows')
    await new Promise(resolve => setTimeout(resolve, 10))
    await nextTick()
    await state.wrapper.vm.choose('save')
    await nav
    expect(save).toHaveBeenCalledOnce()
    expect(state.router.currentRoute.value.path).toBe('/shows')
    state.wrapper.unmount()
  })

  it('discards a draft before continuing navigation', async () => {
    const discard = vi.fn()
    const state = await setupGuard({ isDraftDirty: () => true, saveDraftToLibrary: vi.fn(async () => true), discardDraft: discard })
    const nav = state.router.push('/shows')
    await new Promise(resolve => setTimeout(resolve, 10))
    await nextTick()
    await state.wrapper.vm.choose('discard')
    await nav
    expect(discard).toHaveBeenCalledOnce()
    expect(state.router.currentRoute.value.path).toBe('/shows')
    state.wrapper.unmount()
  })

  it('allows navigation while a TV library save is still pending', async () => {
    const state = await setupGuard({
      isDraftDirty: () => true,
      isDraftSavePending: () => true,
      saveDraftToLibrary: vi.fn(async () => true),
      discardDraft: vi.fn(),
    })
    await state.router.push('/shows')
    expect(state.router.currentRoute.value.path).toBe('/shows')
    expect(state.wrapper.vm.dialogOpen).toBe(false)
    state.wrapper.unmount()
  })

  it('guards a mobile back navigation with the same draft choices', async () => {
    const state = await setupGuard(null)
    await state.router.push('/shows')
    state.current.value = {
      isDraftDirty: () => true,
      saveDraftToLibrary: vi.fn(async () => true),
      discardDraft: vi.fn(),
    }
    const nav = state.router.back()
    await new Promise(resolve => setTimeout(resolve, 10))
    await nextTick()
    expect(state.wrapper.vm.dialogOpen).toBe(true)
    expect(state.router.currentRoute.value.path).toBe('/shows')
    await state.wrapper.vm.choose('continue')
    await nav
    expect(state.router.currentRoute.value.path).toBe('/shows')
    state.wrapper.unmount()
  })
})
