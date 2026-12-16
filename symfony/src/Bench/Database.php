<?php

namespace App\Bench;

use Doctrine\DBAL\Connection;
use Doctrine\DBAL\Exception\RetryableException;
use Doctrine\DBAL\ParameterType;

/** Doctrine DBAL, with integers sent as integers. */
final class Database
{
    public function __construct(private readonly Connection $connection)
    {
    }

    /**
     * @param list<int|string> $params
     *
     * @return list<array<string, mixed>>
     */
    public function all(string $sql, array $params = []): array
    {
        return $this->connection->fetchAllAssociative($sql, $params, self::types($params));
    }

    /**
     * @param list<int|string> $params
     *
     * @return array<string, mixed>|null
     */
    public function one(string $sql, array $params = []): ?array
    {
        return $this->connection->fetchAssociative($sql, $params, self::types($params)) ?: null;
    }

    /** @param list<int|string> $params */
    public function execute(string $sql, array $params): void
    {
        $this->connection->executeStatement($sql, $params, self::types($params));
    }

    public function lastInsertId(): int
    {
        return (int) $this->connection->lastInsertId();
    }

    /**
     * @template T
     *
     * @param \Closure(): T $work
     *
     * @return T
     */
    public function transaction(\Closure $work, int $attempts): mixed
    {
        while (true) {
            try {
                return $this->connection->transactional($work);
            } catch (RetryableException $e) {
                if (--$attempts < 1) {
                    throw $e;
                }
            }
        }
    }

    /**
     * @param list<int|string> $params
     *
     * @return list<ParameterType>
     */
    private static function types(array $params): array
    {
        return array_map(static fn ($value) => \is_int($value) ? ParameterType::INTEGER : ParameterType::STRING, $params);
    }
}
