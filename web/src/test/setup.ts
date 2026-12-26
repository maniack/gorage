// jsdom lacks APIs Vuetify uses for layout.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver

// Used by Vuetify overlays (menus) for positioning.
if (!('visualViewport' in globalThis)) {
  Object.defineProperty(globalThis, 'visualViewport', {
    configurable: true,
    get: () => ({
      width: window.innerWidth,
      height: window.innerHeight,
      offsetLeft: 0,
      offsetTop: 0,
      scale: 1,
      addEventListener() {},
      removeEventListener() {},
    }),
  })
}

// jsdom's matchMedia ignores window.innerWidth (it assumes 1024px), so tests
// could not render the phone layout. Evaluate width queries against
// innerWidth; everything else (e.g. prefers-color-scheme) does not match.
window.matchMedia = (query: string): MediaQueryList => {
  const min = /min-width:\s*(\d+(?:\.\d+)?)px/.exec(query)
  const max = /max-width:\s*(\d+(?:\.\d+)?)px/.exec(query)
  const matches = (min || max) !== null && (!min || window.innerWidth >= Number(min[1])) && (!max || window.innerWidth <= Number(max[1]))
  return {
    matches,
    media: query,
    onchange: null,
    addEventListener() {},
    removeEventListener() {},
    addListener() {},
    removeListener() {},
    dispatchEvent: () => false,
  }
}

// v-infinite-scroll loads when its sentinel intersects the viewport; jsdom
// has no layout, so report every observed element as visible once.
class IntersectionObserverStub {
  constructor(private readonly callback: IntersectionObserverCallback) {}
  observe(target: Element) {
    queueMicrotask(() =>
      this.callback([{ isIntersecting: true, target, intersectionRatio: 1 } as IntersectionObserverEntry], this as unknown as IntersectionObserver),
    )
  }
  unobserve() {}
  disconnect() {}
  takeRecords() {
    return []
  }
}
globalThis.IntersectionObserver ??= IntersectionObserverStub as unknown as typeof IntersectionObserver

// Photo previews use object URLs. Node has its own createObjectURL, which
// cannot read jsdom's File objects, so replace it unconditionally.
URL.createObjectURL = () => 'blob:preview'
URL.revokeObjectURL = () => undefined
