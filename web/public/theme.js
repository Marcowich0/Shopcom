// Runs before the first paint, so a chosen theme never flashes the other one.
// Keep the key and the colours in step with src/lib/theme.ts.
;(function () {
  try {
    var choice = localStorage.getItem('shopcom.theme')
    var dark = choice === 'dark' || (choice !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)
    document.documentElement.dataset.theme = dark ? 'dark' : 'light'
    document.querySelector('meta[name="theme-color"]').setAttribute('content', dark ? '#101214' : '#f3f4f5')
  } catch {
    document.documentElement.dataset.theme = 'light'
  }
})()
