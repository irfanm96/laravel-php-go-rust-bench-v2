<?php

namespace App\Http\Controllers;

use App\Bench\Bench;
use App\Bench\Sql;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Inertia\Inertia;
use Inertia\Response;

class PageController extends Controller
{
    public function dashboard(): Response
    {
        $counts = array_column(DB::select(Sql::COUNTS), 'total', 'name');

        return Inertia::render('Dashboard', [
            'counts' => ['products' => $counts['products'] ?? 0, 'customers' => $counts['customers'] ?? 0],
            'latest_orders' => DB::select(Sql::LATEST_ORDERS),
        ]);
    }

    public function products(Request $request): Response
    {
        $q = trim((string) $request->query('q', ''));
        $afterId = max(0, (int) $request->query('after_id', 0));
        $afterName = (string) $request->query('after_name', '');

        $rows = $q === ''
            ? DB::select(Sql::PRODUCTS, [$afterId])
            : DB::select(Sql::SEARCH, [addcslashes($q, '%_\\').'%', $afterName, $afterName, $afterId]);
        $data = array_slice($rows, 0, Bench::PER_PAGE);
        $last = count($rows) > Bench::PER_PAGE ? $data[Bench::PER_PAGE - 1] : null;

        return Inertia::render('Products/Index', [
            'q' => $q,
            'products' => [
                'data' => $data,
                'per_page' => Bench::PER_PAGE,
                'total' => $q === '' ? DB::scalar(Sql::PRODUCT_COUNT) : null,
                'next' => $last ? ['id' => $last->id, 'name' => $last->name] : null,
            ],
        ]);
    }

    public function order(int $id): Response
    {
        $order = DB::selectOne(Sql::ORDER, [$id]);
        abort_if($order === null, 404);

        return Inertia::render('Orders/Show', [
            'order' => [
                'id' => $order->id,
                'status' => $order->status,
                'total_cents' => $order->total_cents,
                'created_at' => $order->created_at,
                'customer' => [
                    'id' => $order->customer_id,
                    'name' => $order->customer_name,
                    'email' => $order->customer_email,
                    'city' => $order->customer_city,
                ],
                'items' => DB::select(Sql::ORDER_ITEMS, [$id]),
            ],
        ]);
    }

    public function sales(Request $request): Response
    {
        return $this->salesReport($request, Sql::SALES);
    }

    public function salesLive(Request $request): Response
    {
        return $this->salesReport($request, Sql::SALES_LIVE);
    }

    private function salesReport(Request $request, string $sql): Response
    {
        $days = min(365, max(1, (int) $request->query('days', 30)));

        return Inertia::render('Reports/Sales', ['days' => $days, 'rows' => DB::select($sql, [$days])]);
    }
}
