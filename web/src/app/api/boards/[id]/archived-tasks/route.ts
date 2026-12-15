import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

// GET /api/boards/{id}/archived-tasks?q&limit&offset: the board's archived
// tasks, newest first, for members of any role. The Go API validates the
// parameters.
export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;

  if (!isID(id)) {
    return invalidID("board");
  }

  // Forward only the parameters the API reads, every value of each, so the
  // API still rejects a repeated one.
  const incoming = new URL(request.url).searchParams;
  const params = new URLSearchParams();
  for (const name of ["q", "limit", "offset"]) {
    for (const value of incoming.getAll(name)) params.append(name, value);
  }
  const query = params.toString();
  const path = `/boards/${id}/archived-tasks${query ? `?${query}` : ""}`;

  return proxyGoAPI(request, path, "GET");
}
