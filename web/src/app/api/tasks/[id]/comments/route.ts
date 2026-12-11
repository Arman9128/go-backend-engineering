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

  const search = new URL(request.url).search;
  return proxyGoAPI(request, `/tasks/${id}/comments${search}`, "GET");
}

export async function POST(
  request: Request,
  context: RouteContext,
): Promise<Response> {
  const { id } = await context.params;
  if (!isID(id)) {
    return invalidID("task");
  }

  return proxyGoAPI(request, `/tasks/${id}/comments`, "POST");
}
