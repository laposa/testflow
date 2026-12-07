const fs = require('fs')
const path = require('path')

// Keys a step may have. The schema validator drops unknown keys without an
// error, so a misspelled key (e.g. resuklt_images) would be ignored.
const STEP_KEYS = ['action', 'input', 'result', 'action_images', 'result_images']

// Image types TestFlow shows; keep in sync with ImageTypes in
// app/internal/testcase/testcase.go.
const IMAGE_EXTENSION = /\.(png|jpe?g|gif|webp|avif|svg)$/i

// validateSteps checks what the schema cannot: unknown step keys, and the
// action_images and result_images lists. An image is a path, or
// { path, caption } when it needs a description. A path is relative to the
// test case's directory, or to the repository root (repoRoot) with a
// leading "/", and the file must exist.
const validateSteps = (content, filePath, repoRoot = process.cwd()) => {
  const errors = []
  const steps = content && Array.isArray(content.steps) ? content.steps : []
  steps.forEach((step, i) => {
    if (!step || typeof step !== 'object') return
    const at = `steps.${i}`
    Object.keys(step).filter(key => !STEP_KEYS.includes(key)).forEach(key => {
      errors.push({ path: `${at}.${key}`, message: `${at}.${key} is not a step field (expected one of ${STEP_KEYS.join(', ')}).` })
    })
    ;['action_images', 'result_images'].forEach(key => {
      if (step[key] === undefined || step[key] === null) return
      const list = Array.isArray(step[key]) ? step[key] : [step[key]]
      list.forEach((entry, j) => {
        const where = `${at}.${key}.${j}`
        const fail = message => errors.push({ path: where, message: `${where}: ${message}` })
        let imagePath = entry
        if (entry && typeof entry === 'object' && !Array.isArray(entry)) {
          const extra = Object.keys(entry).filter(k => k !== 'path' && k !== 'caption')
          if (extra.length) return fail(`unknown field ${extra.join(', ')} (expected path and caption).`)
          if (entry.caption !== undefined && typeof entry.caption !== 'string') return fail('caption must be a string.')
          imagePath = entry.path
        }
        if (typeof imagePath !== 'string' || !imagePath.trim()) return fail('must be an image path or { path, caption }.')
        imagePath = imagePath.trim()
        if (imagePath.includes('://')) return fail(`"${imagePath}" is not a path in the repository.`)
        if (!IMAGE_EXTENSION.test(imagePath)) {
          return fail(`"${imagePath}" is not an image path; put a description in caption: { path, caption }.`)
        }
        const resolved = imagePath.startsWith('/')
          ? path.join(repoRoot, imagePath)
          : path.join(path.dirname(filePath), imagePath)
        const rel = path.relative(repoRoot, resolved)
        if (rel.startsWith('..') || path.isAbsolute(rel)) return fail(`"${imagePath}" is outside the repository.`)
        if (!fs.existsSync(resolved)) return fail(`"${imagePath}" does not exist (looked for ${rel}).`)
      })
    })
  })
  return errors
}

module.exports = { validateSteps, STEP_KEYS }
