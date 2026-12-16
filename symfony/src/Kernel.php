<?php

namespace App;

use Symfony\Bundle\FrameworkBundle\Kernel\MicroKernelTrait;
use Symfony\Component\DependencyInjection\Compiler\CompilerPassInterface;
use Symfony\Component\DependencyInjection\ContainerBuilder;
use Symfony\Component\HttpKernel\Kernel as BaseKernel;

class Kernel extends BaseKernel implements CompilerPassInterface
{
    use MicroKernelTrait;

    /** The Inertia bundle listens to every request. Lazy, it starts Twig for the pages only, not for /api and /up. */
    public function process(ContainerBuilder $container): void
    {
        $container->getDefinition('inertia.service')->setLazy(true);
    }
}
