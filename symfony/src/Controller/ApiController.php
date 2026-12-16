<?php

namespace App\Controller;

use App\Bench\Catalog;
use App\Bench\Database;
use App\Bench\OrdersReport;
use App\Bench\Sql;
use Symfony\Component\HttpFoundation\JsonResponse;
use Symfony\Component\HttpFoundation\Request;
use Symfony\Component\Routing\Attribute\Route;
use Symfony\Contracts\HttpClient\HttpClientInterface;

#[Route('/api')]
final class ApiController
{
    public function __construct(private readonly Database $db, private readonly string $paymentsUrl)
    {
    }

    #[Route('/catalog', methods: 'GET')]
    public function catalog(Request $request): JsonResponse
    {
        return new JsonResponse(Catalog::page(min(100, max(1, (int) $request->query->get('page', '1')))));
    }

    #[Route('/reports/orders', methods: 'GET')]
    public function ordersReport(Request $request, OrdersReport $report): JsonResponse
    {
        return new JsonResponse($report->page(min(50, max(1, (int) $request->query->get('page', '1')))));
    }

    /** Waits for another service, which takes its time (SPEC.md). */
    #[Route('/payments/{id<\d{1,18}>}', methods: 'GET')]
    public function payment(int $id, HttpClientInterface $http): JsonResponse
    {
        $payment = $http->request('GET', "{$this->paymentsUrl}/payments/{$id}")->toArray();

        return new JsonResponse([
            'order_id' => $id,
            'status' => $payment['status'],
            'amount_cents' => $payment['amount_cents'],
        ]);
    }

    #[Route('/customers/{id<\d{1,18}>}', methods: 'GET')]
    public function customer(int $id): JsonResponse
    {
        $customer = $this->db->one(Sql::CUSTOMER, [$id]);

        return $customer === null
            ? new JsonResponse(['message' => 'Not found.'], 404)
            : new JsonResponse($customer);
    }

    #[Route('/orders', methods: 'POST')]
    public function storeOrder(Request $request): JsonResponse
    {
        $input = json_decode($request->getContent(), true);
        $customerId = $input['customer_id'] ?? null;
        $items = $input['items'] ?? null;
        if (! is_int($customerId) || $customerId < 1 || ! is_array($items) || ! array_is_list($items) || count($items) < 1 || count($items) > 10) {
            return new JsonResponse(['message' => 'customer_id and 1 to 10 items are required.'], 422);
        }
        $quantities = [];
        foreach ($items as $item) {
            if (! is_array($item) || ! is_int($item['product_id'] ?? null) || ! is_int($item['quantity'] ?? null)
                || $item['product_id'] < 1 || $item['quantity'] < 1 || $item['quantity'] > 20) {
                return new JsonResponse(['message' => 'Each item needs a product_id and a quantity of 1 to 20.'], 422);
            }
            $quantities[$item['product_id']] = ($quantities[$item['product_id']] ?? 0) + $item['quantity'];
        }
        ksort($quantities);

        // Everything that can be read or checked happens before the transaction, so it stays short.
        if ($this->db->one(Sql::CUSTOMER_EXISTS, [$customerId]) === null) {
            return new JsonResponse(['message' => 'Unknown customer.'], 422);
        }
        $ids = array_keys($quantities);
        $prices = array_column($this->db->all(Sql::PRICES.'('.implode(', ', array_fill(0, count($ids), '?')).')', $ids), 'price_cents', 'id');
        if (count($prices) !== count($ids)) {
            return new JsonResponse(['message' => 'Unknown product.'], 422);
        }
        $total = 0;
        foreach ($quantities as $productId => $quantity) {
            $total += $prices[$productId] * $quantity;
        }
        $taken = json_encode(array_map(fn ($id, $quantity) => ['product_id' => $id, 'quantity' => $quantity], $ids, $quantities));

        $orderId = $this->db->transaction(function () use ($customerId, $items, $prices, $total, $taken): int {
            $this->db->execute(Sql::INSERT_ORDER, [$customerId, $total]);
            $orderId = $this->db->lastInsertId();
            $values = [];
            foreach ($items as $item) {
                array_push($values, $orderId, $item['product_id'], $item['quantity'], $prices[$item['product_id']]);
            }
            $this->db->execute(Sql::INSERT_ITEMS.implode(', ', array_fill(0, count($items), '(?, ?, ?, ?)')), $values);
            $this->db->execute(Sql::TAKE_STOCK, [$taken]);

            return $orderId;
        }, attempts: 3);

        return new JsonResponse(['id' => $orderId, 'total_cents' => $total], 201);
    }
}
