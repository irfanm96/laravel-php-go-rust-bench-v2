<?php

namespace App\Controller;

use Symfony\Component\HttpFoundation\Response;
use Symfony\Component\Routing\Attribute\Route;

final class UpController
{
    #[Route('/up', methods: 'GET')]
    public function __invoke(): Response
    {
        return new Response('ok', 200, ['Content-Type' => 'text/plain']);
    }
}
