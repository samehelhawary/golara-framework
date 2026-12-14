# Laravel 13: the application, built once with Composer, then served by
# PHP-FPM (target fpm, behind nginx.Dockerfile) or Octane on FrankenPHP
# (target octane). DB_PERSISTENT=1 makes the PDO connection persistent.
FROM composer:2 AS app
WORKDIR /src
RUN composer create-project "laravel/laravel:^13" app --prefer-dist --no-interaction --no-progress
WORKDIR /src/app
RUN composer require laravel/octane --no-interaction --no-progress
COPY files/ ./
RUN true \
 && sed -i "s#health: '/up',#health: '/up',\n        then: function () { require __DIR__.'/../routes/bench.php'; },#" bootstrap/app.php \
 && composer install --no-dev --optimize-autoloader --classmap-authoritative --no-interaction --no-progress \
 && rm -f database/database.sqlite \
 && sed -i "/'pgsql' => \[/,/\],/ s#'sslmode' => env('DB_SSLMODE', 'prefer'),#'sslmode' => env('DB_SSLMODE', 'prefer'),\n            'options' => env('DB_PERSISTENT', false) ? [PDO::ATTR_PERSISTENT => true] : [],#" config/database.php \
 && grep -q 'DB_PERSISTENT' config/database.php

# PHP-FPM, behind nginx.
FROM php:8.5-fpm-alpine AS fpm
RUN apk add --no-cache postgresql-dev && docker-php-ext-install pdo_pgsql
COPY opcache.ini /usr/local/etc/php/conf.d/zz-opcache.ini
COPY fpm-pool.conf /usr/local/etc/php-fpm.d/zz-www.conf
RUN rm -f /usr/local/etc/php-fpm.d/www.conf.default && sed -i '/^\[www\]/,$d' /usr/local/etc/php-fpm.d/www.conf
COPY --from=app --chown=www-data:www-data /src/app /app
WORKDIR /app
ENV FPM_CHILDREN=16
CMD ["sh", "-c", "su -s /bin/sh www-data -c 'php artisan optimize' && php-fpm -F"]

# Octane on FrankenPHP: the application stays booted between requests.
FROM dunglas/frankenphp:php8.5-alpine AS octane
RUN install-php-extensions pdo_pgsql pcntl
COPY opcache.ini /usr/local/etc/php/conf.d/zz-opcache.ini
COPY --from=app /src/app /app
WORKDIR /app
ENV OCTANE_WORKERS=8
CMD ["sh", "-c", "php artisan optimize && php artisan octane:start --server=frankenphp --host=0.0.0.0 --port=8000 --workers=${OCTANE_WORKERS} --max-requests=100000"]
