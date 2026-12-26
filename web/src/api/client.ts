import type { NfoWriteOutcome } from "./types";

export class RequestError extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly code?: string,
    readonly write?: NfoWriteOutcome,
    readonly data?: unknown,
  ) {
    super(message);
  }
}

export async function request<T>(
  path: string,
  options: RequestInit = {},
): Promise<T> {
  const response = await fetch(path, {
    credentials: "same-origin",
    ...options,
  });

  if (!response.ok) {
    const data = (await response.json().catch(() => null)) as {
      error?: { message?: string; code?: string };
      write?: NfoWriteOutcome;
    } | null;
    throw new RequestError(
      data?.error?.message ?? `Request failed with status ${response.status}`,
      response.status,
      data?.error?.code,
      data?.write,
      data,
    );
  }

  if (response.status === 204) {
    return undefined as T;
  }

  return response.json() as Promise<T>;
}
