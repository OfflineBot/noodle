#!/bin/sh
# Redeploy noodle on the Coolify host, or only restart the running container.
#
#   NOODLE_DEPLOY_HOST=<ssh host>  the machine that runs Coolify
#   NOODLE_APP_UUID=<uuid>         the Coolify application
#
#   scripts/redeploy.sh            pull the newest commit of the tracked branch
#                                  and rebuild, the way the Coolify button does
#   scripts/redeploy.sh --restart  restart the container, no build
#   scripts/redeploy.sh --status   image tag, container state, health
set -eu

host=${NOODLE_DEPLOY_HOST:?set NOODLE_DEPLOY_HOST to the ssh host running Coolify}
uuid=${NOODLE_APP_UUID:?set NOODLE_APP_UUID to the Coolify application uuid}
filter="--filter label=coolify.applicationUuid=$uuid"

case ${1:-deploy} in
status | --status)
    ssh "$host" "docker ps $filter --format '{{.Names}}\t{{.Image}}\t{{.Status}}'"
    ;;
--restart | restart)
    ssh "$host" "docker ps $filter --format '{{.Names}}' | xargs -r docker restart"
    ;;
deploy | --deploy)
    # queue_application_deployment is what Coolify's own deploy endpoint calls,
    # so this needs no API token and shows up in the deployment list.
    php="\$app = App\\Models\\Application::where('uuid','$uuid')->firstOrFail(); \$id = new_public_id(); queue_application_deployment(application: \$app, deployment_uuid: \$id); echo \$id;"
    # One line: a newline inside the remote command would cut the snippet off.
    ssh "$host" "docker exec coolify php artisan tinker --execute=\"$php\""
    echo
    ;;
*)
    echo "usage: $0 [deploy|--restart|--status]" >&2
    exit 2
    ;;
esac
