import type { NextConfig } from 'next'

// The build tells nobody about itself.
process.env.NEXT_TELEMETRY_DISABLED = '1'

// The pages are built to plain files, and the hub serves them itself: there
// is no Node.js where the hub runs. So nothing here may need a server:
// no rewrites, no headers, no image optimisation, no server actions.
//
// While developing, `WHALE_DEV_HUB=http://127.0.0.1:PORT npm run dev` passes
// everything that is not a page on to a hub running on this computer, so the
// pages see the same origin they will be served from.
const hub = process.env.NODE_ENV === 'development' ? process.env.WHALE_DEV_HUB : undefined

const config: NextConfig = {
  reactStrictMode: true,
  poweredByHeader: false,
  // `next dev` would otherwise write an AGENTS.md of its own into this directory.
  agentRules: false,
  images: { unoptimized: true },
  // The same sources give the same files: the name of a build is the version it belongs to.
  generateBuildId: async () => 'whalebridge-' + process.env.npm_package_version,
  ...(hub
    ? {
        rewrites: async () =>
          ['/api/:path*', '/auth/:path*', '/dl/:path*', '/install.sh', '/setup.md', '/healthz'].map(
            (source) => ({ source, destination: hub + source }),
          ),
      }
    : { output: 'export' as const }),
}

export default config
