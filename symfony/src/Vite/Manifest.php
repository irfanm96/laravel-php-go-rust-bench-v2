<?php

namespace App\Vite;

use Symfony\Component\DependencyInjection\EnvVarProcessorInterface;
use Twig\Attribute\AsTwigFunction;

/** Reads what `vite build` wrote: the tags for the page, and the version Inertia compares. */
final class Manifest implements EnvVarProcessorInterface
{
    public function __construct(private readonly string $file)
    {
    }

    #[AsTwigFunction('vite', isSafe: ['html'])]
    public function tags(string $entry): string
    {
        $chunk = json_decode(file_get_contents($this->file), true, flags: \JSON_THROW_ON_ERROR)[$entry];
        $styles = $chunk['css'] ?? [];
        $tags = '';
        foreach ($styles as $css) {
            $tags .= '<link rel="preload" as="style" href="/build/'.$css.'" />';
        }
        $tags .= '<link rel="modulepreload" as="script" href="/build/'.$chunk['file'].'" />';
        foreach ($styles as $css) {
            $tags .= '<link rel="stylesheet" href="/build/'.$css.'" />';
        }

        return $tags.'<script type="module" src="/build/'.$chunk['file'].'"></script>';
    }

    /** `%env(vite_version:…)%`: read on every request, so a new build needs no new cache. */
    public function getEnv(string $prefix, string $name, \Closure $getEnv): string
    {
        return is_file($this->file) ? hash_file('xxh128', $this->file) : '';
    }

    public static function getProvidedTypes(): array
    {
        return ['vite_version' => 'string'];
    }
}
