<?php

namespace App\Bench;

/** Every statement the pages and the API run, word for word the same as in the other applications (SPEC.md). */
final class Sql
{
    public const COUNTS = 'SELECT name, total FROM table_counts';

    public const PRODUCT_COUNT = "SELECT total FROM table_counts WHERE name = 'products'";

    public const LATEST_ORDERS = "SELECT o.id, c.name AS customer_name, o.status, o.total_cents,
            DATE_FORMAT(o.created_at, '%Y-%m-%d %H:%i:%s') AS created_at
        FROM orders o JOIN customers c ON c.id = o.customer_id
        ORDER BY o.id DESC LIMIT 10";

    public const PRODUCTS = 'SELECT p.id, p.sku, p.name, c.name AS category, p.price_cents, p.stock
        FROM products p JOIN categories c ON c.id = p.category_id
        WHERE p.id > ?
        ORDER BY p.id LIMIT 26';

    public const SEARCH = 'SELECT p.id, p.sku, p.name, c.name AS category, p.price_cents, p.stock
        FROM products p JOIN categories c ON c.id = p.category_id
        WHERE p.name LIKE ? AND p.name >= ? AND (p.name > ? OR p.id > ?)
        ORDER BY p.name, p.id LIMIT 26';

    public const ORDER = "SELECT o.id, o.status, o.total_cents, DATE_FORMAT(o.created_at, '%Y-%m-%d %H:%i:%s') AS created_at,
            c.id AS customer_id, c.name AS customer_name, c.email AS customer_email, c.city AS customer_city
        FROM orders o JOIN customers c ON c.id = o.customer_id
        WHERE o.id = ?";

    public const ORDER_ITEMS = 'SELECT oi.product_id, p.sku, p.name, oi.quantity, oi.unit_price_cents
        FROM order_items oi JOIN products p ON p.id = oi.product_id
        WHERE oi.order_id = ?
        ORDER BY oi.id';

    public const SALES = "SELECT DATE_FORMAT(d.day, '%Y-%m-%d') AS day, d.orders, d.revenue_cents
        FROM daily_sales d
        WHERE d.day >= DATE('2026-12-01') - INTERVAL ? DAY AND d.day < DATE('2026-12-01')
        ORDER BY d.day";

    /** Slow on purpose: the same report without the rollup, reading every order of the period. */
    public const SALES_LIVE = "SELECT DATE_FORMAT(o.created_at, '%Y-%m-%d') AS day, COUNT(*) AS orders,
            CAST(SUM(o.total_cents) AS SIGNED) AS revenue_cents
        FROM orders o
        WHERE o.created_at >= DATE('2026-12-01') - INTERVAL ? DAY AND o.created_at < DATE('2026-12-01')
        GROUP BY day
        ORDER BY day";

    /** The orders the application groups itself. */
    public const ORDERS_RANGE = "SELECT o.customer_id, o.status, o.total_cents,
            DATE_FORMAT(o.created_at, '%Y-%m-%d %H:%i:%s') AS created_at
        FROM orders o
        WHERE o.id > ? AND o.id <= ?";

    public const CUSTOMER = 'SELECT c.id, c.name, c.email, c.city, COUNT(o.id) AS orders_count,
            CAST(COALESCE(SUM(o.total_cents), 0) AS SIGNED) AS lifetime_cents
        FROM customers c LEFT JOIN orders o ON o.customer_id = c.id
        WHERE c.id = ?
        GROUP BY c.id';

    public const CUSTOMER_EXISTS = 'SELECT id FROM customers WHERE id = ?';

    /** Followed by the list of ids in parentheses. */
    public const PRICES = 'SELECT id, price_cents FROM products WHERE id IN ';

    public const INSERT_ORDER = "INSERT INTO orders (customer_id, status, total_cents, created_at)
        VALUES (?, 'paid', ?, '2026-12-01 00:00:00')";

    /** Followed by one group of values per item. */
    public const INSERT_ITEMS = 'INSERT INTO order_items (order_id, product_id, quantity, unit_price_cents) VALUES ';

    /** One statement for the whole order. The products come sorted by id, so two orders never wait on each other. */
    public const TAKE_STOCK = "UPDATE JSON_TABLE(?, '$[*]' COLUMNS (product_id INT UNSIGNED PATH '$.product_id',
            quantity INT PATH '$.quantity')) i
        STRAIGHT_JOIN products p ON p.id = i.product_id
        SET p.stock = p.stock - i.quantity";
}
