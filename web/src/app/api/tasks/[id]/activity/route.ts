import { isID, invalidID, proxyGoAPI } from "@/lib/server/go-api";

type RouteContext = {
  params: Promise<{ id: string }>;
};

export async function GET(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;

  if (!isID(id)) {
    return invalidID("task");
  }

  const query = new URL(request.url).searchParams.toString();
  const path = `/tasks/${id}/activity${query ? `?${query}` : ""}`;

  return proxyGoAPI(request, path, "GET");
}
