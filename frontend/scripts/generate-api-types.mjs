// Writes the TypeScript types of the public API from its OpenAPI document, so that the
// frontend follows the contract which the backend tests check. With --check it writes
// nothing and fails when the checked-in types differ.
//
// Every schema keeps its name. A JSON body that an operation describes inline is named after
// the operation: <OperationId>Request or <OperationId>Response.

import { execFileSync } from 'node:child_process'
import { readFileSync, writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { load } from 'js-yaml'
import { compile } from 'json-schema-to-typescript'

const document = fileURLToPath(new URL('../../docs/architecture/openapi.yaml', import.meta.url))
const output = fileURLToPath(new URL('../src/shared/api/generated.ts', import.meta.url))
const biome = fileURLToPath(new URL('../node_modules/.bin/biome', import.meta.url))
const schemaPrefix = '#/components/schemas/'

/** Replaces each reference by the name of its type, so that every schema compiles on its own. */
function named(schema) {
  if (Array.isArray(schema)) return schema.map(named)
  if (typeof schema !== 'object' || schema === null) return schema
  if (typeof schema.$ref !== 'string') {
    // Only a fixed length, such as a battle's two sides, becomes a tuple.
    const { minItems, maxItems, ...rest } = schema
    const kept = minItems === maxItems ? schema : rest
    return Object.fromEntries(Object.entries(kept).map(([key, value]) => [key, named(value)]))
  }
  if (!schema.$ref.startsWith(schemaPrefix)) throw new Error(`Unsupported reference ${schema.$ref}`)
  return { description: schema.description, tsType: schema.$ref.slice(schemaPrefix.length) }
}

/** The JSON bodies that operations describe inline, by type name. */
function inlineBodies(paths) {
  const bodies = []
  for (const methods of Object.values(paths)) {
    for (const { operationId, requestBody, responses } of Object.values(methods)) {
      if (!operationId) continue
      const name = operationId[0].toUpperCase() + operationId.slice(1)
      const success = Object.entries(responses).find(([status]) => status.startsWith('2'))?.[1]
      bodies.push([`${name}Request`, requestBody], [`${name}Response`, success])
    }
  }
  return bodies
    .map(([name, body]) => [name, body?.content?.['application/json']?.schema])
    .filter(([, schema]) => schema && !schema.$ref)
}

async function generate() {
  const { components, paths } = load(readFileSync(document, 'utf8'))
  const types = []
  for (const [name, schema] of [...Object.entries(components.schemas), ...inlineBodies(paths)]) {
    types.push(await compile(named(schema), name, { additionalProperties: false, bannerComment: '', format: false }))
  }
  const text = [
    '// Generated from docs/architecture/openapi.yaml by scripts/generate-api-types.mjs.',
    '// Do not edit: change the document and run `npm run generate:api`.\n',
    ...types,
  ].join('\n')
  return execFileSync(biome, ['format', `--stdin-file-path=${output}`], { input: text, encoding: 'utf8' })
}

const text = await generate()
if (!process.argv.includes('--check')) writeFileSync(output, text)
else if (readFileSync(output, 'utf8') !== text) {
  console.error('src/shared/api/generated.ts does not match docs/architecture/openapi.yaml. Run: npm run generate:api')
  process.exitCode = 1
}
