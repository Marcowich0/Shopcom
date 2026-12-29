import type { SVGProps } from 'react'

// One set, drawn on a 20 px grid with a 1.6 px line.
const paths = {
  list: 'M7.5 5h9M7.5 10h9M7.5 15h9M3.5 5h.01M3.5 10h.01M3.5 15h.01',
  plan: 'M4.5 2.75h11v14.5l-2.2-1.4-1.65 1.4L10 15.85l-1.65 1.4-1.65-1.4-2.2 1.4zM7.5 7h5M7.5 10.5h5',
  history: 'M3 10a7 7 0 1 0 2.2-5.1L3 7M3 3.2V7h3.8M10 6.2V10l2.6 1.6',
  settings:
    'M3 6h7.5M14.5 6H17M3 14h2.5M9.5 14H17M12.5 4a2 2 0 1 0 0 4 2 2 0 0 0 0-4M7.5 12a2 2 0 1 0 0 4 2 2 0 0 0 0-4',
  project: 'M2.8 5h4.9l1.8 2.1h7.7v8.4H2.8z',
  plus: 'M10 4v12M4 10h12',
  minus: 'M4 10h12',
  check: 'M4 10.5l4 4 8-9',
  more: 'M4.7 9.5a.5.5 0 1 0 0 1 .5.5 0 0 0 0-1M10 9.5a.5.5 0 1 0 0 1 .5.5 0 0 0 0-1M15.3 9.5a.5.5 0 1 0 0 1 .5.5 0 0 0 0-1',
  close: 'M5 5l10 10M15 5L5 15',
  external: 'M8 4.5H4.5v11h11V12M11.5 3.5h5v5M16.2 3.8L9.5 10.5',
  back: 'M12 4.5L6.5 10l5.5 5.5',
  next: 'M8 4.5l5.5 5.5L8 15.5',
  down: 'M4.5 7.5L10 13l5.5-5.5',
  lower: 'M10 3v9M6 8.5l4 4 4-4M4 16.5h12',
  raise: 'M10 17V8M6 11.5l4-4 4 4M4 3.5h12',
  refresh: 'M16.5 10a6.5 6.5 0 1 1-1.9-4.6l1.9 1.9M16.5 3.4v3.9h-3.9',
  search: 'M9 3.5a5.5 5.5 0 1 0 0 11 5.5 5.5 0 0 0 0-11M13 13l3.8 3.8',
  edit: 'M12.6 4.4l3 3M4 16l.8-3.6 9-9a1.4 1.4 0 0 1 2 0l.8.8a1.4 1.4 0 0 1 0 2l-9 9z',
  trash: 'M3.5 5.5h13M8 5.5V3.5h4v2M5 5.5l.8 11h8.4l.8-11M8.4 8.8v4.6M11.6 8.8v4.6',
  warning: 'M10 3.2l7.3 13H2.7zM10 8v3.6M10 13.9h.01',
  info: 'M10 2.8a7.2 7.2 0 1 0 0 14.4 7.2 7.2 0 0 0 0-14.4M10 9.2v4.2M10 6.6h.01',
  offline: 'M3 3l14 14M5.2 8.7a8 8 0 0 1 2.3-1.3M10.6 6.7a8 8 0 0 1 4.6 2M7.4 11.7a4.4 4.4 0 0 1 3.2-1.1M10 15h.01',
  truck:
    'M2.5 5h9v8.5h-9zM11.5 8h3l3 2.8v2.7h-6zM5.8 15.7a1.6 1.6 0 1 0 0-3.2 1.6 1.6 0 0 0 0 3.2M14.2 15.7a1.6 1.6 0 1 0 0-3.2 1.6 1.6 0 0 0 0 3.2',
  link: 'M8.3 11.7a3 3 0 0 0 4.3 0l3-3a3 3 0 1 0-4.3-4.3l-.9.9M11.7 8.3a3 3 0 0 0-4.3 0l-3 3a3 3 0 1 0 4.3 4.3l.9-.9',
  copy: 'M7 7h9.5v9.5H7zM13 7V3.5H3.5V13H7',
  share: 'M10 12.5V3M6.5 6.2L10 2.7l3.5 3.5M6.5 9h-2v7.5h11V9h-2',
  image: 'M3.5 4h13v12h-13zM3.5 13.5l3.8-3.8 3 3 2-2 4.2 4.2M13 7.4h.01',
} as const

export type IconName = keyof typeof paths

/** Decoration beside a text or inside a labelled button, so it is hidden from screen readers. */
export function Icon({ name, size = 20, ...rest }: { name: IconName; size?: number } & SVGProps<SVGSVGElement>) {
  return (
    <svg
      className="icon"
      width={size}
      height={size}
      viewBox="0 0 20 20"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.6"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      focusable="false"
      {...rest}
    >
      <path d={paths[name]} />
    </svg>
  )
}

/** The app's mark, the same file as its icon. */
export function Mark({ size = 28 }: { size?: number }) {
  return <img src="/icons/icon.svg" width={size} height={size} alt="" />
}

/** Google's own mark in its own colours, which its rules for a sign-in button ask for. */
export function GoogleMark({ size = 20 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 48 48" aria-hidden="true" focusable="false">
      <path
        fill="#EA4335"
        d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"
      />
      <path
        fill="#4285F4"
        d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"
      />
      <path
        fill="#FBBC05"
        d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"
      />
      <path
        fill="#34A853"
        d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"
      />
    </svg>
  )
}
