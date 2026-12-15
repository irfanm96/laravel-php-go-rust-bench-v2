-- The benchmark schema, the same for all applications. The PHP app creates it (`php artisan bench:install`) and
-- owns the data; the Go and Rust apps only read and write these tables.

CREATE TABLE IF NOT EXISTS categories (
    id INT UNSIGNED NOT NULL PRIMARY KEY,
    name VARCHAR(80) NOT NULL
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS products (
    id INT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    category_id INT UNSIGNED NOT NULL,
    sku VARCHAR(20) NOT NULL,
    name VARCHAR(120) NOT NULL,
    price_cents INT UNSIGNED NOT NULL,
    stock INT NOT NULL,
    created_at DATETIME NOT NULL,
    UNIQUE KEY products_sku_unique (sku),
    -- InnoDB appends the primary key, so this index is also in (name, id) order: what the search page walks.
    KEY products_name_index (name),
    KEY products_category_index (category_id)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS customers (
    id INT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    name VARCHAR(120) NOT NULL,
    email VARCHAR(160) NOT NULL,
    city VARCHAR(80) NOT NULL,
    created_at DATETIME NOT NULL,
    UNIQUE KEY customers_email_unique (email)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS orders (
    id INT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    customer_id INT UNSIGNED NOT NULL,
    status VARCHAR(16) NOT NULL,
    total_cents INT UNSIGNED NOT NULL,
    created_at DATETIME NOT NULL,
    KEY orders_created_at_index (created_at),
    -- Covering: a customer's order count and lifetime value come from the index alone.
    KEY orders_customer_total_index (customer_id, total_cents)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS order_items (
    id INT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
    order_id INT UNSIGNED NOT NULL,
    product_id INT UNSIGNED NOT NULL,
    quantity SMALLINT UNSIGNED NOT NULL,
    unit_price_cents INT UNSIGNED NOT NULL,
    KEY order_items_order_index (order_id)
) ENGINE=InnoDB;

-- Row totals for the dashboard and the product list, instead of COUNT(*) on every request. Nothing in the benchmark
-- adds products or customers; an application that does would update this in the same transaction.
CREATE TABLE IF NOT EXISTS table_counts (
    name VARCHAR(32) NOT NULL PRIMARY KEY,
    total INT UNSIGNED NOT NULL
) ENGINE=InnoDB;

-- One row per finished day, what a nightly job would write. The sales report covers finished days only (everything
-- before the anchor date), and new orders are dated at the anchor, so no request ever has to update it.
CREATE TABLE IF NOT EXISTS daily_sales (
    day DATE NOT NULL PRIMARY KEY,
    orders INT UNSIGNED NOT NULL,
    revenue_cents BIGINT UNSIGNED NOT NULL
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS bench_state (
    k VARCHAR(32) NOT NULL PRIMARY KEY,
    v VARCHAR(255) NOT NULL
) ENGINE=InnoDB;
