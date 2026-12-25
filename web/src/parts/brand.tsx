export function Brand() {
  return (
    <a className="brand" href="/">
      <svg aria-hidden="true" viewBox="0 0 48 38">
        <path
          fill="var(--acc)"
          d="M3 23Q19 4 33 21Q35 15 31 10Q38 9 40 15Q43 10 48 11Q47 19 40 21Q36 34 18 33Q7 32 3 23"
        />
        <g fill="none" strokeWidth="2.4" strokeLinecap="round">
          <path stroke="var(--card)" d="M4 25Q12 33 26 27" />
          <path stroke="var(--acc)" d="M21 9Q21 4 16 4M24 9Q24 3 29 2" />
        </g>
        <circle cx="12" cy="21" r="1.8" fill="var(--card)" />
      </svg>
      鲸桥 <small>WhaleBridge</small>
    </a>
  )
}
