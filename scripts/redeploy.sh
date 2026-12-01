#!/bin/sh
# Redeploy noodle on the Coolify host, or only restart the running container.
#
#   NOODLE_DEPLOY_HOST=<ssh host>  the machine that runs Coolify
#   NOODLE_APP_UUID=<uuid>         the Coolify application
#
#   scripts/redeploy.sh            pull the newest commit of the tracked branch
#                                  and rebuild, the way the Coolify button does
#   scripts/redeploy.sh watch      status and commit of the newest deployment
#   scripts/redeploy.sh restart    restart the container, no build
#   scripts/redeploy.sh status     image tag, container state, health
set -eu

host=${NOODLE_DEPLOY_HOST:?set NOODLE_DEPLOY_HOST to the ssh host running Coolify}
uuid=${NOODLE_APP_UUID:?set NOODLE_APP_UUID to the Coolify application uuid}
filter="--filter label=coolify.applicationUuid=$uuid"

# tinker runs a PHP snippet inside the Coolify container. The snippet travels as
# base64, because quoting PHP through ssh and two shells mangles it otherwise.
tinker() {
    blob=$(printf '%s' "$1" | base64 | tr -d '\n')
    ssh "$host" "echo $blob | base64 -d > /tmp/noodle-tinker.php \
        && docker cp -q /tmp/noodle-tinker.php coolify:/tmp/noodle-tinker.php \
        && docker exec coolify php artisan tinker --execute=\"\$(cat /tmp/noodle-tinker.php)\" \
        ; rm -f /tmp/noodle-tinker.php"
}

case ${1:-deploy} in
status | --status)
    ssh "$host" "docker ps $filter --format '{{.Names}}\t{{.Image}}\t{{.Status}}'"
    ;;
restart | --restart)
    ssh "$host" "docker ps $filter --format '{{.Names}}' | xargs -r docker restart"
    ;;
watch | --watch)
    tinker "\$app = App\\Models\\Application::where('uuid', '$uuid')->firstOrFail();
        \$run = App\\Models\\ApplicationDeploymentQueue::where('application_id', \$app->id)
            ->orderBy('id', 'desc')->first();
        echo \$run ? \$run->status.' '.substr(\$run->commit, 0, 7).' '.\$run->created_at : 'none';"
    ;;
deploy | --deploy)
    # queue_application_deployment is what Coolify's own deploy endpoint calls,
    # so this needs no API token and shows up in the deployment list.
    tinker "\$app = App\\Models\\Application::where('uuid', '$uuid')->firstOrFail();
        \$id = new_public_id();
        queue_application_deployment(application: \$app, deployment_uuid: \$id);
        echo \$id;"
    ;;
*)
    echo "usage: $0 [deploy|watch|restart|status]" >&2
    exit 2
    ;;
esac
