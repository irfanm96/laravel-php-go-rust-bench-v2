<?php

namespace App\Controller;

use App\Bench\Database;
use App\Bench\Sql;
use Nytodev\InertiaBundle\Service\Inertia;
use Symfony\Component\HttpFoundation\Request;
use Symfony\Component\HttpFoundation\Response;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;
use Symfony\Component\HttpKernel\Kernel;
use Symfony\Component\Routing\Attribute\Route;

final class PageController
{
    private const PER_PAGE = 25;

    public function __construct(private readonly Database $db, private readonly Inertia $inertia)
    {
        $inertia->share('app', [
            'name' => 'symfony',
            'framework' => 'Symfony '.Kernel::VERSION.' (PHP-FPM, PHP '.PHP_MAJOR_VERSION.'.'.PHP_MINOR_VERSION.')',
        ]);
    }

    #[Route('/', methods: 'GET')]
    public function dashboard(): Response
    {
        $counts = array_column($this->db->all(Sql::COUNTS), 'total', 'name');

        return $this->inertia->render('Dashboard', [
            'counts' => ['products' => $counts['products'] ?? 0, 'customers' => $counts['customers'] ?? 0],
            'latest_orders' => $this->db->all(Sql::LATEST_ORDERS),
        ]);
    }

    #[Route('/products', methods: 'GET')]
    public function products(Request $request): Response
    {
        $q = trim((string) $request->query->get('q', ''));
        $afterId = max(0, (int) $request->query->get('after_id', '0'));
        $afterName = (string) $request->query->get('after_name', '');

        $rows = $q === ''
            ? $this->db->all(Sql::PRODUCTS, [$afterId])
            : $this->db->all(Sql::SEARCH, [addcslashes($q, '%_\\').'%', $afterName, $afterName, $afterId]);
        $data = array_slice($rows, 0, self::PER_PAGE);
        $last = count($rows) > self::PER_PAGE ? $data[self::PER_PAGE - 1] : null;

        return $this->inertia->render('Products/Index', [
            'q' => $q,
            'products' => [
                'data' => $data,
                'per_page' => self::PER_PAGE,
                'total' => $q === '' ? $this->db->one(Sql::PRODUCT_COUNT)['total'] ?? null : null,
                'next' => $last ? ['id' => $last['id'], 'name' => $last['name']] : null,
            ],
        ]);
    }

    #[Route('/orders/{id<\d{1,18}>}', methods: 'GET')]
    public function order(int $id): Response
    {
        $order = $this->db->one(Sql::ORDER, [$id]) ?? throw new NotFoundHttpException();

        return $this->inertia->render('Orders/Show', [
            'order' => [
                'id' => $order['id'],
                'status' => $order['status'],
                'total_cents' => $order['total_cents'],
                'created_at' => $order['created_at'],
                'customer' => [
                    'id' => $order['customer_id'],
                    'name' => $order['customer_name'],
                    'email' => $order['customer_email'],
                    'city' => $order['customer_city'],
                ],
                'items' => $this->db->all(Sql::ORDER_ITEMS, [$id]),
            ],
        ]);
    }

    #[Route('/reports/sales', methods: 'GET')]
    public function sales(Request $request): Response
    {
        return $this->salesReport($request, Sql::SALES);
    }

    #[Route('/reports/sales/live', methods: 'GET')]
    public function salesLive(Request $request): Response
    {
        return $this->salesReport($request, Sql::SALES_LIVE);
    }

    private function salesReport(Request $request, string $sql): Response
    {
        $days = min(365, max(1, (int) $request->query->get('days', '30')));

        return $this->inertia->render('Reports/Sales', ['days' => $days, 'rows' => $this->db->all($sql, [$days])]);
    }
}
