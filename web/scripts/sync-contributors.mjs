import { mkdir, rename, writeFile } from 'node:fs/promises'

const repository = 'JuanNiangDev/JuanNiang-Neo'
const root = new URL('../', import.meta.url)
const headers = { Accept: 'application/vnd.github+json', 'User-Agent': 'JuanNiang-Neo-contributors' }
if (process.env.GITHUB_TOKEN) headers.Authorization = `Bearer ${process.env.GITHUB_TOKEN}`

// About uses a local release snapshot and never needs a live GitHub request.
const people = []
for (let page = 1; ; page++) {
  const response = await fetch(`https://api.github.com/repos/${repository}/contributors?per_page=100&page=${page}`, {
    headers, signal: AbortSignal.timeout(15000),
  })
  if (!response.ok) throw new Error(`GitHub contributors: HTTP ${response.status}; previous snapshot unchanged`)
  const rows = await response.json()
  people.push(...rows)
  if (rows.length < 100) break
}

const contributors = await Promise.all(people.map(async person => {
  if (!Number.isSafeInteger(person.id) || person.id <= 0) throw new Error('Invalid contributor ID')
  const url = new URL(person.avatar_url)
  if (url.origin !== 'https://avatars.githubusercontent.com') throw new Error('Unexpected avatar host')
  url.searchParams.set('s', '128')
  const response = await fetch(url, { signal: AbortSignal.timeout(15000) })
  if (!response.ok) throw new Error(`Avatar download: HTTP ${response.status}`)
  const extension = { 'image/png': 'png', 'image/jpeg': 'jpg', 'image/webp': 'webp', 'image/gif': 'gif' }[response.headers.get('content-type')?.split(';')[0]]
  if (!extension) throw new Error('Unsupported avatar format')
  const bytes = new Uint8Array(await response.arrayBuffer())
  if (bytes.length > 512000) throw new Error('Avatar exceeds size limit')
  return {
    record: {
      login: person.login,
      url: `https://github.com/${encodeURIComponent(person.login)}`,
      avatar: `/contributors/${person.id}.${extension}`,
      contributions: person.contributions,
      type: person.type,
    },
    bytes,
  }
}))

await mkdir(new URL('public/contributors/', root), { recursive: true })
await mkdir(new URL('src/data/', root), { recursive: true })
for (const { record, bytes } of contributors) await writeFile(new URL(`public${record.avatar}`, root), bytes)
const snapshot = {
  repository,
  updated_at: new Date().toISOString(),
  contributors: contributors.map(item => item.record).sort((a, b) => b.contributions - a.contributions || a.login.localeCompare(b.login)),
}
const target = new URL('src/data/contributors.json', root)
const temporary = new URL('src/data/contributors.json.tmp', root)
await writeFile(temporary, JSON.stringify(snapshot, null, 2) + '\n')
await rename(temporary, target)
console.log(`Updated ${snapshot.contributors.length} contributors from ${repository}`)
