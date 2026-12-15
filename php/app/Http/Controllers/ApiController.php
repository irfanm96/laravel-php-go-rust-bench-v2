<?php

namespace App\Http\Controllers;

use App\Bench\Catalog;
use App\Bench\OrdersReport;
use App\Bench\Sql;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Facades\Http;

class ApiController extends Controller
{
    public function catalog(Request $request): JsonResponse
    {
        return response()->json(Catalog::page(min(100, max(1, (int) $request->query('page', 1)))));
    }

    public function ordersReport(Request $request): JsonResponse
    {
        return response()->json(OrdersReport::page(min(50, max(1, (int) $request->query('page', 1)))));
    }

    /** Waits for another service, which takes its time (SPEC.md). */
    public function payment(int $id): JsonResponse
    {
        $payment = Http::get(config('services.payments.url')."/payments/{$id}")->throw()->json();

        return response()->json([
            'order_id' => $id,
            'status' => $payment['status'],
            'amount_cents' => $payment['amount_cents'],
        ]);
    }

    public function customer(int $id): JsonResponse
    {
        $customer = DB::selectOne(Sql::CUSTOMER, [$id]);

        return $customer === null
            ? response()->json(['message' => 'Not found.'], 404)
            : response()->json($customer);
    }

    public function storeOrder(Request $request): JsonResponse
    {
        $customerId = $request->input('customer_id');
        $items = $request->input('items');
        if (! is_int($customerId) || $customerId < 1 || ! is_array($items) || ! array_is_list($items) || count($items) < 1 || count($items) > 10) {
            return response()->json(['message' => 'customer_id and 1 to 10 items are required.'], 422);
        }
        $quantities = [];
        foreach ($items as $item) {
            if (! is_array($item) || ! is_int($item['product_id'] ?? null) || ! is_int($item['quantity'] ?? null)
                || $item['product_id'] < 1 || $item['quantity'] < 1 || $item['quantity'] > 20) {
                return response()->json(['message' => 'Each item needs a product_id and a quantity of 1 to 20.'], 422);
            }
            $quantities[$item['product_id']] = ($quantities[$item['product_id']] ?? 0) + $item['quantity'];
        }
        ksort($quantities);

        // Everything that can be read or checked happens before the transaction, so it stays short.
        if (DB::selectOne(Sql::CUSTOMER_EXISTS, [$customerId]) === null) {
            return response()->json(['message' => 'Unknown customer.'], 422);
        }
        $ids = array_keys($quantities);
        $prices = array_column(DB::select(Sql::PRICES.'('.implode(', ', array_fill(0, count($ids), '?')).')', $ids), 'price_cents', 'id');
        if (count($prices) !== count($ids)) {
            return response()->json(['message' => 'Unknown product.'], 422);
        }
        $total = 0;
        foreach ($quantities as $productId => $quantity) {
            $total += $prices[$productId] * $quantity;
        }
        $taken = json_encode(array_map(fn ($id, $quantity) => ['product_id' => $id, 'quantity' => $quantity], $ids, $quantities));

        $orderId = DB::transaction(function () use ($customerId, $items, $prices, $total, $taken): int {
            DB::insert(Sql::INSERT_ORDER, [$customerId, $total]);
            $orderId = (int) DB::getPdo()->lastInsertId();
            $values = [];
            foreach ($items as $item) {
                array_push($values, $orderId, $item['product_id'], $item['quantity'], $prices[$item['product_id']]);
            }
            DB::insert(Sql::INSERT_ITEMS.implode(', ', array_fill(0, count($items), '(?, ?, ?, ?)')), $values);
            DB::update(Sql::TAKE_STOCK, [$taken]);

            return $orderId;
        }, attempts: 3);

        return response()->json(['id' => $orderId, 'total_cents' => $total], 201);
    }
}
