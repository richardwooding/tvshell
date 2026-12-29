export class ApiError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

async function handle<T>(r: Response): Promise<T> {
  if (r.status === 204) return undefined as T;
  const text = await r.text();
  let body: unknown = undefined;
  try {
    body = text ? JSON.parse(text) : undefined;
  } catch {
    /* not JSON */
  }
  if (!r.ok) {
    const msg = (body as { error?: string } | undefined)?.error ?? (text || r.statusText);
    throw new ApiError(r.status, msg);
  }
  return body as T;
}

const base = { "X-Tvshell-Client": "admin" };

export const api = {
  get: <T>(path: string) => fetch(path, { credentials: "same-origin" }).then((r) => handle<T>(r)),
  send: <T>(method: string, path: string, body?: unknown) =>
    fetch(path, {
      method,
      credentials: "same-origin",
      headers: body === undefined ? base : { ...base, "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    }).then((r) => handle<T>(r)),
  upload: <T>(path: string, file: File) => {
    const fd = new FormData();
    fd.append("file", file);
    return fetch(path, { method: "POST", credentials: "same-origin", headers: base, body: fd }).then((r) =>
      handle<T>(r),
    );
  },
};
