// Move executable inline scripts emitted by Nuxt into hashed files under
// /_nuxt so the dashboard can run under a strict `script-src 'self'` CSP.
import { createHash } from 'node:crypto'
import { mkdir, readFile, readdir, writeFile } from 'node:fs/promises'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

const publicDir = fileURLToPath(new URL('../.output/public/', import.meta.url))
const nuxtDir = join(publicDir, '_nuxt')
const scriptRe = /<script(?![^>]*\bsrc=)([^>]*)>([\s\S]*?)<\/script>/g

function executable(attrs) {
  const type = /\btype\s*=\s*"([^"]*)"/.exec(attrs)?.[1]?.toLowerCase()
  if (!type) return true
  return type === 'module' || type === 'text/javascript' || type === 'application/javascript'
}

await mkdir(nuxtDir, { recursive: true })
const entries = (await readdir(publicDir)).filter((name) => name.endsWith('.html'))
let converted = 0

for (const name of entries) {
  const path = join(publicDir, name)
  const html = await readFile(path, 'utf8')
  const extracted = []

  let next = html.replace(scriptRe, (match, attrs, body) => {
    if (!executable(attrs)) return match
    const hash = createHash('sha256').update(body).digest('hex').slice(0, 16)
    const file = `inline-${hash}.js`
    extracted.push({ file, body, module: /\btype\s*=\s*"module"/.test(attrs) })
    return `\u0000STRANOS_INLINE_${extracted.length - 1}\u0000`
  })

  if (!extracted.length) continue

  for (let i = 0; i < extracted.length; i++) {
    await writeFile(join(nuxtDir, extracted[i].file), extracted[i].body, 'utf8')
  }

  const marker = new RegExp(String.fromCharCode(0) + 'STRANOS_INLINE_(\\d+)' + String.fromCharCode(0), 'g')
  next = next.replace(marker, (_, index) => {
    // Attributes are not needed: these are classic scripts executed in order.
    const item = extracted[Number(index)]
    return `<script${item.module ? ' type="module"' : ''} src="/_nuxt/${item.file}"></script>`
  })

  await writeFile(path, next, 'utf8')
  converted++
}

console.log(`externalized inline scripts in ${converted} html files`)
