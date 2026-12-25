// Excalidraw loads its fonts from a public CDN by default. The interview whiteboard serves them from this site instead, so a person's drawing
// never makes a request to anyone else. Run before `next dev` and `next build` (see package.json).
import { cpSync, existsSync, mkdirSync } from "node:fs"
import { dirname, join } from "node:path"
import { fileURLToPath } from "node:url"

const root = join(dirname(fileURLToPath(import.meta.url)), "..")
const from = join(root, "node_modules", "@excalidraw", "excalidraw", "dist", "prod", "fonts")
const to = join(root, "public", "excalidraw-assets", "fonts")
if (!existsSync(from)) {
  console.warn("excalidraw fonts not found: run pnpm install first")
  process.exit(0)
}
mkdirSync(to, { recursive: true })
cpSync(from, to, { recursive: true })
