<?php

namespace App\Bench;

/** GET /api/catalog: the same work in every language, without the database (SPEC.md). */
final class Catalog
{
    private const ROWS = 500;

    /** @return array<string, mixed> */
    public static function page(int $page): array
    {
        $products = [];
        for ($i = 1; $i <= self::ROWS; $i++) {
            $id = ($page - 1) * self::ROWS + $i;
            $stock = 100 + $id % 400;
            if ($stock < 200) {
                continue;
            }
            $category = 1 + $id % 50;
            $products[] = [
                'id' => $id,
                'sku' => sprintf('SKU-%06d', $id),
                'name' => Dataset::WORDS[($id * 7) % 20].' '.Dataset::NOUNS[($id * 13) % 20].' '.$id,
                'category' => sprintf('%ss %02d', Dataset::NOUNS[($category - 1) % 20], $category),
                'price_cents' => 199 + ($id * 7919) % 99800,
                'stock' => $stock,
            ];
        }
        usort($products, fn ($a, $b) => [$a['price_cents'], $a['id']] <=> [$b['price_cents'], $b['id']]);

        $categories = [];
        foreach ($products as $p) {
            $categories[$p['category']] ??= ['category' => $p['category'], 'products' => 0, 'value_cents' => 0];
            $categories[$p['category']]['products']++;
            $categories[$p['category']]['value_cents'] += $p['price_cents'] * $p['stock'];
        }
        ksort($categories, SORT_STRING);

        return [
            'page' => $page,
            'total' => count($products),
            'data' => array_slice($products, 0, 100),
            'categories' => array_values($categories),
        ];
    }
}
