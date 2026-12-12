import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

// GET /api/boards/{id}/activity?limit&offset: the board's workflow history.
export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;

  if (!isID(id)) {
    return invalidID("board");
  }

  const query = new URL(request.url).searchParams.toString();
  const path = `/boards/${id}/activity${query ? `?${query}` : ""}`;

  return proxyGoAPI(request, path, "GET");
}
