// 两个标志共用纸飞机的折线造型。全部随程序离线打包。
export function Mark() {
  return (
    <svg viewBox="0 0 32 32" width="26" height="26" aria-hidden="true">
      <rect width="32" height="32" rx="10" fill="#275bf5" />
      <path fill="#fff" d="M5 15 27 6 20 26 14 19 23 10 12 17Z" />
      <path fill="#b3d7ff" d="m12 17 11-7-9 9-2 5Z" />
    </svg>
  )
}

export function Sky() {
  return (
    <svg className="sky" viewBox="0 0 400 145" fill="none" aria-hidden="true">
      <defs>
        <linearGradient id="wing" x1="0" x2=".85" y1="0" y2=".7">
          <stop stopColor="#a3d8ff" />
          <stop offset=".53" stopColor="#5f9bff" />
          <stop offset="1" stopColor="#2052ed" />
        </linearGradient>
        <linearGradient id="tip" x2="1" y2=".6">
          <stop stopColor="#1a54e4" />
          <stop offset="1" stopColor="#80c5ff" />
        </linearGradient>
        <radialGradient id="mist">
          <stop stopColor="#c2deff" stopOpacity=".85" />
          <stop offset="1" stopColor="#e9f3ff" stopOpacity="0" />
        </radialGradient>
      </defs>
      <ellipse cx="218" cy="74" rx="179" ry="75" fill="url(#mist)" />
      <g fill="white">
        <path d="M0 116c13-16 23-21 40-21 0-30 44-40 58-7 20-5 39 5 43 28Z" opacity=".84" />
        <path d="M275 106q9-22 35-18c6-34 53-34 63 0q19-1 27 18Z" opacity=".78" />
      </g>
      <path
        d="M19 124c57 17 135-3 117-32-13-20-48 6-14 19 17 7 45-1 77-27"
        stroke="#719def"
        strokeWidth="1.7"
        strokeLinecap="round"
        strokeDasharray="4 6"
      />
      <path d="M148 51 275 14 198 77Z" fill="url(#tip)" />
      <path d="M198 77 275 14 190 102Z" fill="#2043bf" />
      <path d="M190 102 207 72 236 81Z" fill="#92bcff" />
      <path d="M207 72 275 14 240 103Z" fill="url(#wing)" />
      <path d="m148 51 127-37-97 43Z" fill="white" opacity=".45" />
      <path d="M207 72 275 14 216 76Z" fill="white" opacity=".42" />
      <g fill="#75a8ff">
        <path d="m124 42 2.4 6.6L133 51l-6.6 2.4L124 60l-2.4-6.6L115 51l6.6-2.4Z" />
        <path d="m281 73 1.7 4.3L287 79l-4.3 1.7L281 85l-1.7-4.3L275 79l4.3-1.7Z" />
        <circle cx="150" cy="26" r="2" />
        <circle cx="292" cy="48" r="2.3" />
      </g>
    </svg>
  )
}
