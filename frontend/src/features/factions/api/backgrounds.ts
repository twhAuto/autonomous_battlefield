// Client for generation availability, idempotent background-draft requests, and job
// polling, including quota details on rejected requests.

import type {
  CreateGenerationRequest,
  GenerationInput,
  GenerationJob,
  GenerationOptions,
} from '../../../shared/api/generated'
import { createApiClient } from '../../../shared/api/request'

export type {
  GenerationInput as BackgroundInput,
  GenerationJob as BackgroundJob,
  GenerationOptions,
} from '../../../shared/api/generated'

export class GenerationError extends Error {
  constructor(
    message: string,
    public status?: number,
    public options?: GenerationOptions,
  ) {
    super(message)
  }
}
const request = createApiClient(GenerationError)
const path = '/v1/faction-background-generations'
export async function generationOptions(signal?: AbortSignal): Promise<GenerationOptions> {
  const response = await request(`${path}/options`, { signal })
  if (!response.ok) throw new GenerationError('Generation availability could not be loaded.', response.status)
  return response.json()
}
export async function generateBackground(
  input: GenerationInput,
  idempotencyKey: string,
  signal?: AbortSignal,
): Promise<GenerationJob> {
  const response = await request(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ...input, idempotencyKey } satisfies CreateGenerationRequest),
    signal,
  })
  if (response.status === 429)
    throw new GenerationError(
      'Generation limit reached. Wait for the cooldown or daily reset.',
      429,
      await response.json(),
    )
  if (!response.ok)
    throw new GenerationError(
      response.status === 503
        ? 'Background generation is unavailable. You can still write a background.'
        : 'Background generation could not be queued.',
      response.status,
    )
  return response.json()
}
export async function backgroundJob(id: string, signal?: AbortSignal): Promise<GenerationJob> {
  const response = await request(`${path}/${encodeURIComponent(id)}`, { signal })
  if (!response.ok) throw new GenerationError('Background generation status could not be loaded.', response.status)
  return response.json()
}
