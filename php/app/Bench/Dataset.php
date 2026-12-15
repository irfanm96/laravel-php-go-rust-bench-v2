<?php

namespace App\Bench;

use Illuminate\Support\Facades\DB;

/**
 * The dataset (SPEC.md): generated once with SQL only (deterministic, no randomness). The load test only appends
 * orders and changes stock, so reset() undoes exactly that instead of copying five million rows back.
 */
final class Dataset
{
    public const TABLES = ['categories', 'products', 'customers', 'orders', 'order_items'];

    public const SIZES = ['categories' => 50, 'products' => 50_000, 'customers' => 200_000, 'orders' => 1_000_000];

    /** The seeded stock of a product, from its id alone. */
    private const STOCK = '100 + n % 400';

    /** Rows deleted per reset step: each step stays well under ten seconds. */
    private const STEP_ROWS = 50_000;

    public const WORDS = ['Ultra', 'Classic', 'Smart', 'Eco', 'Pro', 'Mini', 'Max', 'Fresh', 'Prime', 'Urban',
        'Royal', 'Swift', 'Bright', 'Pure', 'Nova', 'Solid', 'Lunar', 'Coral', 'Amber', 'Arctic'];

    public const NOUNS = ['Kettle', 'Lamp', 'Chair', 'Bottle', 'Backpack', 'Charger', 'Speaker', 'Mug', 'Blender',
        'Towel', 'Notebook', 'Headphones', 'Jacket', 'Sneakers', 'Watch', 'Wallet', 'Pillow', 'Toaster', 'Fan', 'Mixer'];

    private const FIRST = ['Amal', 'Nimal', 'Kasun', 'Dilini', 'Sachini', 'Ruwan', 'Tharindu', 'Ishara', 'Chamari',
        'Lahiru', 'Nadeesha', 'Pradeep', 'Sanduni', 'Heshan', 'Malsha', 'Dinuka', 'Yasodha', 'Kavindu', 'Rashmi', 'Thilina'];

    private const LAST = ['Perera', 'Fernando', 'Silva', 'Jayasinghe', 'Bandara', 'Wijesinghe', 'Gunawardena',
        'Ratnayake', 'Dissanayake', 'Herath', 'Karunaratne', 'Senanayake', 'Abeysekera', 'Weerasinghe', 'Rajapaksa',
        'Gamage', 'Liyanage', 'Kumara', 'Samarasinghe', 'Mendis'];

    private const CITIES = ['Colombo', 'Kandy', 'Galle', 'Jaffna', 'Negombo', 'Matara', 'Kurunegala', 'Anuradhapura',
        'Ratnapura', 'Badulla', 'Trincomalee', 'Batticaloa', 'Nuwara Eliya', 'Kalutara', 'Gampaha', 'Hambantota',
        'Polonnaruwa', 'Vavuniya', 'Kegalle', 'Puttalam'];

    /** Creates the tables when missing; safe to run on every deploy. */
    public static function install(): void
    {
        DB::unprepared(file_get_contents(database_path('bench-schema.sql')));
    }

    /** Complete only when every seeding step ran. */
    public static function seeded(): bool
    {
        return self::state('seed') === 'done';
    }

    /** The seeding steps, in order: each one stays well under ten seconds on a small server. */
    public static function seedSteps(): array
    {
        $steps = ['numbers', 'categories', 'products', 'customers'];
        for ($from = 1; $from <= self::SIZES['orders']; $from += 100_000) {
            $steps[] = "orders:{$from}";
        }
        $steps[] = 'totals';
        $steps[] = 'analyze';

        return $steps;
    }

    /**
     * Runs one seeding step (`$restart` empties the tables and starts from scratch).
     *
     * @return array{done: bool, progress: float, step: string}
     */
    public static function seedStep(bool $restart = false): array
    {
        $state = $restart ? null : self::state('seed');
        if ($state === 'done') {
            return ['done' => true, 'progress' => 1.0, 'step' => 'seeded'];
        }
        $steps = self::seedSteps();
        $index = (int) $state;
        self::runSeedStep($steps[$index]);
        $done = $index + 1 >= count($steps);
        self::remember('seed', $done ? 'done' : (string) ($index + 1));

        return ['done' => $done, 'progress' => round(($index + 1) / count($steps), 4), 'step' => 'seed '.$steps[$index]];
    }

    private static function runSeedStep(string $step): void
    {
        $quote = fn (array $values) => implode(', ', array_map(fn ($v) => DB::getPdo()->quote($v), $values));
        $anchor = DB::getPdo()->quote(Bench::ANCHOR);

        if ($step === 'numbers') {
            DB::table('bench_state')->delete();
            foreach ([...self::TABLES, 'table_counts', 'daily_sales'] as $table) {
                DB::statement("TRUNCATE TABLE {$table}");
            }
            DB::statement('DROP TABLE IF EXISTS bench_seq');
            DB::statement('CREATE TABLE bench_seq (n INT UNSIGNED NOT NULL PRIMARY KEY) ENGINE=InnoDB');
            DB::statement('DROP TABLE IF EXISTS bench_digit');
            DB::statement('CREATE TABLE bench_digit (d TINYINT UNSIGNED NOT NULL) ENGINE=InnoDB');
            DB::statement('INSERT INTO bench_digit VALUES (0),(1),(2),(3),(4),(5),(6),(7),(8),(9)');
            DB::statement('INSERT INTO bench_seq (n)
                SELECT 1 + a.d + b.d * 10 + c.d * 100 + d.d * 1000 + e.d * 10000 + f.d * 100000
                FROM bench_digit a, bench_digit b, bench_digit c, bench_digit d, bench_digit e, bench_digit f');
            DB::statement('DROP TABLE bench_digit');
        } elseif ($step === 'categories') {
            DB::statement('INSERT INTO categories (id, name)
                SELECT n, CONCAT(ELT(1 + (n - 1) % 20, '.$quote(self::NOUNS).'), "s ", LPAD(n, 2, "0"))
                FROM bench_seq WHERE n <= ?', [self::SIZES['categories']]);
        } elseif ($step === 'products') {
            DB::statement('INSERT INTO products (id, category_id, sku, name, price_cents, stock, created_at)
                SELECT n, 1 + n % 50, CONCAT("SKU-", LPAD(n, 6, "0")),
                    CONCAT(ELT(1 + (n * 7) % 20, '.$quote(self::WORDS).'), " ", ELT(1 + (n * 13) % 20, '.$quote(self::NOUNS).'), " ", n),
                    199 + (n * 7919) % 99800, '.self::STOCK.', '.$anchor.' - INTERVAL n MINUTE
                FROM bench_seq WHERE n <= ?', [self::SIZES['products']]);
        } elseif ($step === 'customers') {
            DB::statement('INSERT INTO customers (id, name, email, city, created_at)
                SELECT n, CONCAT(ELT(1 + (n * 3) % 20, '.$quote(self::FIRST).'), " ", ELT(1 + (n * 11) % 20, '.$quote(self::LAST).')),
                    CONCAT("customer", n, "@example.com"), ELT(1 + (n * 17) % 20, '.$quote(self::CITIES).'),
                    '.$anchor.' - INTERVAL (n * 2) MINUTE
                FROM bench_seq WHERE n <= ?', [self::SIZES['customers']]);
        } elseif (str_starts_with($step, 'orders:')) {
            // Items first (1–7 per order, about 4 on average), then the orders with their totals from the items.
            $from = (int) substr($step, 7);
            $to = $from + 99_999;
            DB::statement('INSERT INTO order_items (order_id, product_id, quantity, unit_price_cents)
                SELECT o.n, 1 + (o.n * 7 + j.n * 7919) % 50000, 1 + (o.n + j.n) % 5, p.price_cents
                FROM bench_seq o
                JOIN bench_seq j ON j.n <= 1 + (o.n * 31) % 7
                JOIN products p ON p.id = 1 + (o.n * 7 + j.n * 7919) % 50000
                WHERE o.n BETWEEN ? AND ?
                ORDER BY o.n, j.n', [$from, $to]);
            DB::statement('INSERT INTO orders (id, customer_id, status, total_cents, created_at)
                SELECT i.order_id, 1 + (i.order_id * 7919) % 200000,
                    ELT(1 + i.order_id % 10, "paid", "paid", "paid", "paid", "paid", "paid", "paid", "refunded", "pending", "cancelled"),
                    SUM(i.quantity * i.unit_price_cents),
                    '.$anchor.' - INTERVAL ((i.order_id * 104729) % 63072000) SECOND
                FROM order_items i WHERE i.order_id BETWEEN ? AND ?
                GROUP BY i.order_id', [$from, $to]);
        } elseif ($step === 'totals') {
            DB::statement('INSERT INTO table_counts (name, total)
                SELECT "products", COUNT(*) FROM products UNION ALL SELECT "customers", COUNT(*) FROM customers');
            DB::statement('INSERT INTO daily_sales (day, orders, revenue_cents)
                SELECT DATE(created_at), COUNT(*), SUM(total_cents) FROM orders WHERE created_at < '.$anchor.'
                GROUP BY DATE(created_at)');
        } elseif ($step === 'analyze') {
            DB::statement('DROP TABLE IF EXISTS bench_seq');
            self::remember('last_item', (string) DB::table('order_items')->max('id'));
            self::analyze();
        }
    }

    /**
     * One reset step, called until `done`: deletes the orders placed since seeding in chunks, then restores the stock
     * and the AUTO_INCREMENT counters. It keeps no state, so a reset left half-way just continues.
     *
     * @return array{done: bool, progress: float, step: string}
     */
    public static function resetStep(): array
    {
        $seeded = ['order_items' => (int) self::state('last_item'), 'orders' => self::SIZES['orders']];
        foreach ($seeded as $table => $last) {
            $deleted = DB::table($table)->where('id', '>', $last)->limit(self::STEP_ROWS)->delete();
            if ($deleted > 0) {
                return ['done' => false, 'progress' => $table === 'orders' ? 0.6 : 0.3, 'step' => "deleted {$deleted} new {$table}"];
            }
        }
        $stock = str_replace('n', 'id', self::STOCK);
        DB::statement("UPDATE products SET stock = {$stock} WHERE stock <> {$stock}");
        foreach ($seeded as $table => $last) {
            DB::statement("ALTER TABLE {$table} AUTO_INCREMENT = ".($last + 1));
        }
        self::analyze();

        return ['done' => true, 'progress' => 1.0, 'step' => 'restored'];
    }

    /** @return array<string, int> */
    public static function counts(): array
    {
        $out = [];
        foreach (self::TABLES as $table) {
            $out[$table] = DB::table($table)->count();
        }

        return $out;
    }

    private static function analyze(): void
    {
        // ANALYZE answers rows, so it has to be read like a query.
        DB::select('ANALYZE TABLE '.implode(', ', [...self::TABLES, 'table_counts', 'daily_sales']));
    }

    private static function state(string $key): ?string
    {
        return DB::table('bench_state')->where('k', $key)->value('v');
    }

    private static function remember(string $key, string $value): void
    {
        DB::table('bench_state')->updateOrInsert(['k' => $key], ['v' => $value]);
    }
}
