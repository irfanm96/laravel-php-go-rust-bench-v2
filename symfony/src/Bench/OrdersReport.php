<?php

namespace App\Bench;

/** GET /api/reports/orders: reads 20,000 orders and groups them in the application, not in SQL (SPEC.md). */
final class OrdersReport
{
    private const ROWS = 20_000;

    public function __construct(private readonly Database $db)
    {
    }

    /** @return array<string, mixed> */
    public function page(int $page): array
    {
        $revenue = 0;
        $statuses = $months = $customers = [];
        $rows = $this->db->all(Sql::ORDERS_RANGE, [($page - 1) * self::ROWS, $page * self::ROWS]);
        foreach ($rows as $o) {
            $revenue += $o['total_cents'];

            $statuses[$o['status']] ??= ['status' => $o['status'], 'orders' => 0, 'revenue_cents' => 0];
            $statuses[$o['status']]['orders']++;
            $statuses[$o['status']]['revenue_cents'] += $o['total_cents'];

            $month = substr($o['created_at'], 0, 7);
            $months[$month] ??= ['month' => $month, 'orders' => 0, 'revenue_cents' => 0];
            $months[$month]['orders']++;
            $months[$month]['revenue_cents'] += $o['total_cents'];

            $customers[$o['customer_id']] ??= ['customer_id' => $o['customer_id'], 'orders' => 0, 'revenue_cents' => 0];
            $customers[$o['customer_id']]['orders']++;
            $customers[$o['customer_id']]['revenue_cents'] += $o['total_cents'];
        }
        ksort($statuses, SORT_STRING);
        ksort($months, SORT_STRING);
        usort($customers, fn ($a, $b) => [$b['revenue_cents'], $a['customer_id']] <=> [$a['revenue_cents'], $b['customer_id']]);

        return [
            'page' => $page,
            'orders' => count($rows),
            'revenue_cents' => $revenue,
            'statuses' => array_values($statuses),
            'months' => array_values($months),
            'customers' => array_slice($customers, 0, 10),
        ];
    }
}
