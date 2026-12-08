# Guía de uso — vault-tui

TUI interactiva para explorar y gestionar secretos en motores **KV v2** de
HashiCorp Vault: navegar carpetas, ver un secreto y su historial de
versiones, crear secretos, guardar ediciones como nueva versión, renombrar
secretos/carpetas y borrar (soft-delete o destrucción permanente). También
da de alta AppRoles para External Secrets Operator, y todo se puede hacer
además desde la línea de comandos. La interfaz está en inglés y en español
(ver [Idioma](#idioma)).

![vault-tui: navegar secretos, mostrar valores, historial y editor](images/tui.gif)

> Las capturas y grabaciones usan un `vault server -dev` desechable con
> datos inventados. Se generan con [`demo/record.sh`](demo/record.sh).

---

## 1. Requisitos

- Go 1.26+ (`brew install go` si no lo tienes)
- Acceso de red a tu servidor Vault
- Uno de los métodos de auth soportados habilitado en ese Vault: **OIDC**
  (por defecto), **token**, **userpass** o **LDAP** — ver §4

## 2. Compilar

```sh
cd ~/vault-tui
go build -o vault-tui .
```

Esto genera el binario `vault-tui` en la carpeta del proyecto.

## 3. Arrancar

```sh
./vault-tui --addr https://vault.example.com
```

También puedes fijar variables de entorno en vez de flags:

| Flag            | Variable de entorno   | Por defecto | Notas |
|-----------------|-------------------------|-------------|-------|
| `--addr`        | `VAULT_ADDR`            | —           | obligatorio |
| `--namespace`   | `VAULT_NAMESPACE`       | —           | solo Vault Enterprise |
| `--auth-method` | `VAULT_AUTH_METHOD`     | `oidc`      | `oidc`, `token`, `userpass` o `ldap` — ver §4 |
| `--version`     | —                       | —           | muestra versión, autor y repo, y sale |
| `--lang`        | `VAULT_TUI_LANG`        | según `LANG` | idioma de la interfaz: `en` o `es` — ver [Idioma](#idioma) |
| `--debug-log`   | `VAULT_TUI_DEBUG_LOG`   | —           | vuelca logs de depuración a este fichero; ver §9.1 |

Flags específicos de cada método de auth (`--oidc-*`, `--token`, `--username`/`--password`, `--userpass-mount`, `--ldap-mount`) están detallados en §4.

Ejemplo dejándolo fijado en tu shell:

```sh
export VAULT_ADDR=https://vault.example.com
./vault-tui
```

### Idioma

La TUI, la ayuda y los mensajes de la CLI y los avisos de login están en
inglés y en español. El idioma se elige por este orden: `--lang`,
`VAULT_TUI_LANG` y después el idioma del sistema (`LC_ALL`, `LC_MESSAGES`,
`LANG`; cualquier `es*` es español). Si no, se usa inglés.

```sh
./vault-tui --lang es                       # TUI en español
export VAULT_TUI_LANG=es                    # fijarlo para siempre en tu shell
./vault-tui --lang en kv ls acme/           # forzar inglés puntualmente
```

Lo que está pensado para scripts no se traduce nunca: la salida `--json`,
las líneas `clave: valor` de `approle`, las claves de los secretos y las
rutas de Vault salen igual en cualquier idioma. Los atajos de teclado
tampoco cambian.

---

## 4. Qué pasa al arrancar (autenticación)

1. La app busca un token cacheado en `~/.vault-token` (el mismo fichero que
   usa el CLI oficial `vault`, así que ambos comparten sesión). Si es
   válido, entra directo sin pedir login — salte al paso 4 (excepto con
   `--auth-method=token`, que siempre usa el token que le pases, ver 4.2).
2. Si no hay token o ha caducado, ejecuta el flujo del método de login
   elegido con `--auth-method`/`VAULT_AUTH_METHOD` (por defecto `oidc`).
3. El token nuevo se guarda en `~/.vault-token` para la próxima vez.

### 4.1 OIDC (por defecto)

```sh
./vault-tui --addr https://vault.example.com
```

| Flag           | Variable de entorno | Por defecto | Notas |
|----------------|----------------------|-------------|-------|
| `--oidc-mount` | `VAULT_OIDC_MOUNT`   | `oidc`      | mount del método OIDC — confírmalo con el admin de tu Vault si no es `oidc` |
| `--oidc-role`  | `VAULT_OIDC_ROLE`    | —           | vacío = usa el rol por defecto del mount |
| `--oidc-port`  | `VAULT_OIDC_PORT`    | `8250`      | puerto local de callback; ver §5 |

Abre tu navegador contra el proveedor OIDC configurado en Vault. Completas
el login ahí (o se completa solo si ya tenías sesión SSO activa). Al
terminar verás "**Login successful — you can close this tab**" y vuelves a
la terminal, donde la TUI arranca sola.

**Importante:** este paso abre un navegador real y puede completar un login
de verdad si ya tienes sesión SSO activa — no es una simulación.

### 4.2 Token

```sh
./vault-tui --addr https://vault.example.com --auth-method=token --token s.xxxxxxxxxxxx
# o, mejor si comparte terminal/máquina con otros procesos:
export VAULT_TOKEN=s.xxxxxxxxxxxx
./vault-tui --addr https://vault.example.com --auth-method=token
```

Usa el token directamente (se valida con un self-lookup contra Vault) — no
hay paso de login interactivo. Útil si ya tienes un token de otra
herramienta o método. **Este modo ignora la caché**: siempre usa el token
que le pases, y lo sobrescribe en `~/.vault-token` si es válido.

### 4.3 Userpass / LDAP

```sh
./vault-tui --addr https://vault.example.com --auth-method=userpass
./vault-tui --addr https://vault.example.com --auth-method=ldap
```

| Flag               | Variable de entorno     | Por defecto | Notas |
|---------------------|---------------------------|------------|-------|
| `--username`        | `VAULT_USERNAME`         | —          | si se omite, se pide por terminal |
| `--password`        | `VAULT_PASSWORD`         | —          | si se omite, se pide por terminal **sin eco** (no se ve lo que escribes). Evita pasarla por flag/env en máquinas compartidas, ya que queda visible para otros procesos locales (`ps`, `/proc`) |
| `--userpass-mount`  | `VAULT_USERPASS_MOUNT`   | `userpass` | mount del método userpass |
| `--ldap-mount`      | `VAULT_LDAP_MOUNT`       | `ldap`     | mount del método LDAP |

Inicia sesión con usuario/contraseña contra el método `userpass` o `ldap`
de Vault.

### Forzar un nuevo login

Borra el token cacheado y vuelve a arrancar:

```sh
rm ~/.vault-token
./vault-tui --addr https://vault.example.com
```

---

## 5. Detalle del puerto de callback OIDC (8250)

La app monta un pequeño servidor HTTP local para recibir la redirección del
login (`http://localhost:8250/oidc/callback`), exactamente el mismo puerto
que usa `vault login -method=oidc`. Se hace así a propósito: es muy
probable que ese puerto ya esté en la lista `allowed_redirect_uris` del
role OIDC en Vault y en la app registrada en tu proveedor OIDC, así que
funciona sin tocar nada.

Si el puerto 8250 está ocupado por otro proceso, la app prueba
automáticamente 8251–8259. Si necesitas forzar uno concreto (por ejemplo
porque solo ese está permitido en tu configuración OIDC):

```sh
./vault-tui --addr https://vault.example.com --oidc-port 8260
```

En ese caso tendrías que añadir `http://localhost:8260/oidc/callback` a la
lista de redirect URIs permitidas en Vault y en tu proveedor OIDC — si no,
el login fallará con un error del proveedor sobre "redirect_uri no coincide".

---

## 6. Navegación general

```
Mounts (motores KV) → Explorador de carpetas/secretos → Detalle de secreto → Historial de versiones
```

- **Mounts**: lista los motores `kv` montados. Solo se puede entrar en los
  de versión 2 (versionados). Los de v1 aparecen listados pero no se
  pueden abrir.
- **Explorador**: dentro de un mount, navegas por carpetas (que en Vault
  KV v2 no son más que prefijos de path) y secretos.
- **Detalle de secreto**: muestra las claves/valores de la versión
  seleccionada (por defecto la última).
- **Historial de versiones**: lista todas las versiones con su fecha y si
  están borradas/destruidas; puedes abrir cualquiera en modo lectura.

## 7. Atajos de teclado

| Pantalla | Teclas |
|---|---|
| Mounts | `↑/↓` moverse · `enter` abrir · `a` gestor de AppRole · `/` filtrar · `q` salir |
| Gestor AppRole | `tab`/`↑/↓` moverse · `enter` siguiente campo / ejecutar acción · `1`–`7` ejecutar acción · `ctrl+p` elegir cliente · `m` mostrar/ocultar secret_id · `esc` volver |
| Editor de política | escribir · `ctrl+s` guardar · `ctrl+r` volver a la plantilla por defecto · `esc` cancelar |
| Explorador | `enter` abrir · `n` nuevo secreto · `N` nueva carpeta · `e` editar (nueva versión, solo secretos) · `c` copiar · `x` mover (secretos o carpetas enteras) · `r` renombrar · `d`/`D` borrar/destruir (solo secretos) · `esc`/`backspace` subir un nivel |
| Explorador (con copia/movimiento armado) | `p` pegar en la carpeta actual · `esc` cancelar — la navegación (`enter`, subir nivel, cambiar de mount) funciona con normalidad para poder llegar a cualquier destino |
| Detalle de secreto | `m` mostrar/ocultar valores · `e` editar · `c` copiar · `x` mover · `v` historial de versiones · `r` renombrar · `d` borrar · `D` destruir · `esc` volver |
| Historial de versiones | `↑/↓` moverse · `enter` ver esa versión (solo lectura) · `esc` volver |
| Editor de claves/valores | escribir para editar · `tab`/`shift+tab` cambiar de campo · `↑/↓` cambiar de fila · `ctrl+n` añadir fila · `ctrl+x` quitar fila · `ctrl+s` guardar · `esc` cancelar |
| Prompts de nombre/rename | escribir · `enter` confirmar · `esc` cancelar |
| Confirmación | `y` confirmar · `n`/`esc` cancelar |

La línea de ayuda de abajo del explorador es **contextual**: solo muestra
los atajos que de verdad aplican al elemento seleccionado. Si tienes una
carpeta seleccionada, `e`/`d`/`D` desaparecen (no se pueden editar/borrar
directamente, solo renombrar); en cuanto seleccionas un secreto, vuelven a
aparecer.

**`ctrl+c` cierra la app desde cualquier pantalla, sin excepción** — incluso
con un campo de texto enfocado (editor, rename, prompt de nuevo nombre). Es
el único atajo garantizado en todos los contextos. `q` también cierra, pero
solo en las pantallas de navegación (mounts, explorador, detalle de
secreto) y nunca mientras estás escribiendo, para poder usar la letra "q"
con normalidad en nombres/valores/filtros.

### Filtro (`/`)

El filtro usa coincidencia por **subcadena** (no *fuzzy*): al escribir,
solo quedan los elementos cuyo nombre contiene literalmente lo que has
tecleado, en orden y sin huecos — así "sec" solo casa con nombres que
contienen "sec", no con cualquier cosa que tenga esas letras sueltas por
medio. Mientras el filtro está activo, todas las teclas (incluida `q`, `n`,
`e`, `r`, `d`, `h`...) van al cuadro de búsqueda, no a los atajos de la
pantalla.

---

## 8. Operaciones explicadas

### Crear un secreto nuevo
En el explorador, `n` → escribe el path relativo a la carpeta actual
(puede incluir `/` para crear subcarpetas implícitas, ya que en Vault KV v2
las carpetas no existen como objeto, solo como prefijo de path) → `enter`
→ te lleva al editor de claves/valores → añade pares con `ctrl+n` →
`ctrl+s` para guardar.

### Crear una carpeta vacía
En el explorador, `N` (mayúscula) → escribe el nombre (puede incluir `/`
para anidar, p. ej. `equipo/proyecto`) → `enter`. A diferencia de `n`, esto
no te lleva al editor: la carpeta se crea al momento y vuelves al
explorador viéndola ya en la lista.

Por debajo, como Vault KV v2 no tiene un objeto "carpeta" real (el `LIST`
de Vault solo devuelve prefijos que tienen al menos un secreto real
dentro), lo que hace `N` es crear un secreto placeholder llamado `.keep`
dentro de la carpeta nueva — es lo único que hace que la carpeta aparezca
en los listados. Lo verás en el explorador marcado como
"🧷 .keep (placeholder — safe to delete)": es un secreto normal, así que
puedes borrarlo tú mismo con `d`/`D` en cuanto añadas algo real ahí dentro,
o dejarlo — no molesta.

### Editar / crear nueva versión
Cada vez que guardas con `ctrl+s`, Vault crea una **versión nueva completa**
del secreto (no hay parcheo campo a campo a nivel de almacenamiento). Por
eso el editor precarga todas las claves existentes: si borras una fila y
guardas, esa clave desaparece en la nueva versión.

El editor muestra dos columnas (KEY / VALUE) con la fila activa resaltada
en azul y el resto atenuadas, para que se vea claro en qué campo estás
escribiendo — clave o valor.

#### Valores: texto plano o JSON
El campo de valor acepta lo que ya tecleabas (texto plano — contraseñas,
tokens, URLs...) y además **JSON real**: números, `true`/`false`, `null`,
objetos `{"a":1}` o arrays `["x","y"]`. A la derecha de cada fila aparece
una etiqueta en vivo que te dice cómo se va a guardar ese valor:

- `text` — se guarda tal cual, como string (comportamiento de siempre).
- `json·number`, `json·bool`, `json·null`, `json·object`, `json·array`,
  `json·string` — se guarda como ese tipo JSON.

No hace falta activar nada: si lo que escribes es JSON válido, se
interpreta como JSON; si no, se guarda como texto plano — así que valores
normales como `admin` o `hunter2!` siguen funcionando exactamente igual que
antes, sin sorpresas.

**Truco para forzar texto:** si tu secreto es un valor que *parece* JSON
pero en realidad debe ser texto (por ejemplo un PIN `12345` o un código
`true`), enciérralo entre comillas: `"12345"`. Así se guarda como string
`"12345"` en vez de como el número `12345`. Y al revés: cuando reabras un
secreto así, la app ya lo muestra con las comillas puestas automáticamente,
precisamente para que si lo guardas sin tocarlo no cambie de tipo por
accidente.

### Ver historial de versiones
Desde el detalle de un secreto, `v`. Selecciona una versión y `enter` para
verla en modo lectura (no la convierte en la versión activa — para eso
tendrías que copiar sus valores al editor manualmente y guardar).

### Mostrar/ocultar valores
En el detalle de un secreto, los valores aparecen tapados por defecto
(`••••••••`) para que no se vean a simple vista (por encima del hombro,
capturas de pantalla, etc.). Pulsa `m` para revelarlos y `m` otra vez para
volver a ocultarlos. Cada vez que abres un secreto o cambias de versión,
vuelve a arrancar oculto — es una medida de seguridad por defecto, no algo
que se quede "desbloqueado" sin querer. El editor (`e`) sí muestra el valor
real siempre, porque lo necesitas para poder editarlo.

### Renombrar un secreto o una carpeta
`r` sobre el elemento seleccionado en el explorador (o desde el detalle de
un secreto), escribe el nuevo nombre, `enter`. **Funciona igual para
carpetas que para secretos** — si seleccionas una carpeta, mueve *todos*
los secretos que tenga dentro, uno por uno, al nuevo nombre (Vault no
permite renombrar una carpeta sin tocar cada objeto de dentro, así que la
app ya lo hace automáticamente por ti).

**La ruta padre está bloqueada a propósito.** El prompt te muestra la
carpeta contenedora en gris, fija, y solo puedes escribir el nombre final
(ej. si estás renombrando `prueba/secreto`, ves `prueba/` fijo y editas
solo `secreto`). No se puede editar ni borrar esa parte por accidente. Esto
existe porque antes se podía editar el path completo — y bastaba con
borrar de más para mover sin querer un secreto (o una carpeta entera) fuera
de su sitio y liarla. Si necesitas mover un secreto o una carpeta entera a
un sitio *libremente elegido* (no solo renombrarlo en el mismo lugar) —
incluida otra carpeta, otro mount o otro cliente — usa copiar/mover (`c`/`x`
en el explorador), que sigue a continuación.

### Copiar o mover un secreto — o una carpeta entera — a otro sitio (incluso otro cliente/mount)
Esto es distinto de renombrar: aquí sí eliges libremente el destino,
incluso en un motor KV (mount) completamente distinto — por ejemplo, si tu
rol tiene acceso a los mounts de varios clientes, puedes coger un secreto
(o una carpeta entera con todo lo que tenga dentro) de uno y llevarlo a
otro sin salir de la app.

1. Selecciona un secreto **o una carpeta** en el explorador y pulsa `c`
   (copiar, mantiene el original) o `x` (mover, borra el original tras
   copiar con éxito). Sobre una carpeta, esto arrastra recursivamente todos
   los secretos que tenga dentro, en cualquier nivel de subcarpetas.
2. La app te deja en el explorador con un aviso arriba ("Copying/Moving
   ... — browse to a destination..."). Navega con normalidad: `enter` para
   entrar en carpetas, `esc`/`backspace` para subir, incluso puedes volver
   a la lista de mounts y meterte en uno completamente distinto.
3. Cuando estés en la carpeta destino, pulsa `p` para pegar ahí (se guarda
   con el mismo nombre que tenía). `esc` en cualquier momento cancela la
   operación entera sin tocar nada.

Si ya existe algo con ese nombre en el destino, te pide confirmación antes
de sobrescribir (crea una versión nueva ahí, no borra las anteriores). Si
intentas pegar justo en el mismo sitio de origen con `x`, la app lo
rechaza — moverlo sobre sí mismo lo borraría sin dejar copia. Con carpetas
aplica también dentro de sus propias subcarpetas: no puedes pegar una
carpeta dentro de sí misma ni de ninguna carpeta que cuelgue de ella, por
la misma razón (el borrado del origen al final del "mover" se llevaría por
delante la copia recién pegada).

Con carpetas, si algo falla a mitad de camino (por ejemplo, se corta la
conexión), el mensaje de error te dice cuántos secretos se llegaron a
copiar/mover, para que puedas terminar el resto a mano o deshacerlo.

⚠️ **Vault KV v2 no tiene un "rename" atómico nativo.** Esta operación en
realidad hace: leer el dato actual → escribirlo en el path nuevo (empieza
un historial de versiones nuevo ahí) → borrar toda la metadata/versiones
del path viejo. Consecuencias:

- **El historial de versiones antiguo se pierde.** La app avisa de esto
  antes de confirmar.
- Renombrar una **carpeta** mueve *todos* los secretos que haya debajo,
  uno a uno (copia todos primero, luego borra los viejos). Con muchos
  secretos puede tardar unos segundos.
- Si falla a mitad de camino, el mensaje de error te dice cuántos secretos
  se movieron ya, para que puedas terminar el resto a mano o revertir.

### Borrar (`d`) vs Destruir (`D`)
- **`d` — soft-delete**: borra la última versión, pero es recuperable
  (Vault la mantiene hasta que se destruye explícitamente o expira por
  política). Esta app no tiene UI de "undelete" todavía — habría que
  hacerlo con el CLI/API de Vault directamente.
- **`D` — destroy permanente**: borra el secreto y **todo** su historial de
  versiones sin posibilidad de recuperación. Pide confirmación con aviso
  en rojo.
- No hay borrado recursivo de carpetas por diseño (para evitar cargarte un
  subárbol entero sin querer).

### Gestor de AppRole (`a` en la pantalla de mounts)

![Gestor de AppRole](images/approle.gif)

Sustituye a los pasos manuales del alta de un AppRole para ESO
(`vault auth enable approle`, `vault policy write`, `vault write .../role`,
`role-id`, `secret-id` y el login de prueba).

Solo tienes que rellenar **Client**. El resto de campos salen de ahí (se
ven en gris) y puedes cambiarlos:

¿No te acuerdas de cómo se llama el cliente? Pulsa `ctrl+p` y elígelo de
una lista (con `/` para filtrar) con todos los motores KV v2 y los auth
`approle` del servidor. Cada uno lleva la marca `kv` y/o `approle ✓`, así
ves enseguida qué clientes tienen ya AppRole. Al elegir un cliente se borran
el auth path, rol, política y KV mount que hubieras escrito para el anterior
(los TTL se mantienen).

| Campo | Por defecto |
|---|---|
| Auth path | `<cliente>` |
| Role | `eso-<cliente>` |
| Policy | `<cliente>` |
| KV mount | `<cliente>` |
| Role TTL | `2160h` (token_ttl, token_max_ttl, secret_id_ttl) |
| Mount TTL | `2184h` (default/max lease TTL del auth) |

Las acciones están en el orden lógico del alta, así que para un cliente nuevo
las vas haciendo de arriba abajo como un asistente. Para el día a día puedes
lanzar solo la que necesites (por ejemplo, la **5** para renovar el secret-id):

1. **Activar el auth AppRole y ajustar el TTL**: monta `approle` en el path
   si no existe (si ya hay otro tipo de auth en ese path, da error) y ajusta el TTL.
2. **Crear / editar la política**: abre la política si ya existe. Si no,
   carga la plantilla ESO por defecto con los nombres del cliente. Revísala
   y guárdala con `ctrl+s`.
3. **Crear / actualizar el rol**: lo asocia a la política, con usos ilimitados del secret-id.
4. **Ver el role-id**.
5. **Generar un secret-id nuevo**: lee también el role-id. Los secret-id
   anteriores siguen valiendo hasta que caducan. Vault no lo vuelve a
   mostrar, así que guárdalo antes de salir. Sale enmascarado; `m` lo muestra.
6. **Probar el login**: hace el login con role-id + secret-id en un cliente
   aparte (tu sesión no cambia), muestra las políticas y el TTL del token y
   después **revoca ese token de prueba**.
7. **Guardar role-id + secret-id en KV…**: no se guarda nada
   automáticamente. Tú eliges la ruta `<mount>/<path>` (sugerencia:
   `<kv>/approle`). Se escriben `VAULT-ROLE-ID` y
   `VAULT-ROLE-SECRET` como nueva versión, sin tocar las demás claves.

Todas las escrituras piden confirmación. Necesitas un token con permisos
sobre `sys/auth`, `sys/policies/acl` y el auth mount (normalmente uno de
administración).

---

## Modo línea de comandos (sin TUI)

![Comandos approle y kv](images/cli.gif)

Todo lo que hace la TUI se puede hacer también de un tirón desde la
terminal, para scripts, pipelines o simplemente para ir más rápido. Es el
mismo binario, con dos grupos de comandos. Usan los mismos flags de conexión
que la TUI (`--addr`, `--auth-method`, `--token`... o sus variables
`VAULT_*`) y el mismo `~/.vault-token`:

```sh
vault-tui approle <comando> [flags]   # alta AppRole / ESO
vault-tui kv <comando> [flags] <args> # secretos
```

El resultado sale por stdout (con `--json` en formato máquina). El progreso
(`✓ ...`) y los errores salen por stderr. Códigos de salida: `0` OK, `1`
error, `2` uso incorrecto. `vault-tui <grupo> -h` y
`vault-tui <grupo> <comando> -h` enseñan todos los flags. Los flags pueden ir
antes o después de las rutas.

### `vault-tui approle`

| Comando | Qué hace |
|---|---|
| `setup` | Todo de golpe: activa el auth y el TTL, política, rol, role-id, secret-id nuevo y login de prueba. Con `--save-to <mount>/<ruta>` además guarda las credenciales. |
| `enable` | Activa el auth approle (si no existe) y ajusta el TTL |
| `policy` | Escribe la política con la plantilla ESO o `--policy-file`. Con `--print` solo la muestra. |
| `role` | Crea o actualiza el rol |
| `role-id` | Muestra el role-id |
| `secret-id` | Genera un secret-id nuevo (`--test`, `--save-to`) |
| `test` | Login con `--role-id` (por defecto lo lee del rol) y el secret-id de `VAULT_SECRET_ID` (o `--secret-id`). Muestra el token y lo revoca. |
| `clients` | Lista los KV v2 y los auth approle |

`--client` es obligatorio (menos en `clients`). `--auth-path`, `--role`,
`--policy`, `--kv-mount`, `--ttl` y `--mount-ttl` cambian los valores por
defecto, igual que en el formulario de la TUI. Si la política ya existe **se
mantiene**, salvo que pases `--overwrite-policy`, así que relanzar `setup` no
te pisa una política retocada. Como en la TUI, las credenciales solo se
guardan en KV si indicas `--save-to`.

```sh
# Cliente nuevo de principio a fin
vault-tui approle setup --client acme --save-to acme/approle

# Renovar el secret-id, probarlo y guardarlo
vault-tui approle secret-id --client acme --test --save-to acme/approle

# Revisar la política antes de aplicarla
vault-tui approle policy --client acme --print > acme.hcl
vault-tui approle policy --client acme --policy-file acme.hcl --overwrite-policy
```

### `vault-tui kv`

Las rutas son `<mount>/<ruta>`. Una `/` al final indica carpeta.

| Comando | Qué hace |
|---|---|
| `mounts` | Lista los motores KV |
| `ls <mount>[/<carpeta>/]` | Lista una carpeta |
| `get <ruta>` | Muestra un secreto. `--version N`, y `--field CLAVE` saca solo ese valor tal cual |
| `put <ruta> k=v ...` | Escribe una versión nueva. `k=@fichero` lee un fichero. `--merge` conserva las demás claves (por defecto se reemplazan, como en el editor). Los valores se interpretan como JSON si se puede, igual que en el editor. |
| `versions <ruta>` | Historial de versiones |
| `mkdir <carpeta>` | Carpeta vacía (crea el `.keep`) |
| `rename <ruta> <nombre-nuevo>` | Renombra un secreto, o una carpeta si acaba en `/`. Solo cambia el último tramo. |
| `cp <origen> <carpeta-destino>` | Copia un secreto o una carpeta entera (`origen/`) dentro de una carpeta, con el mismo nombre. Vale entre mounts distintos. |
| `mv <origen> <carpeta-destino>` | Igual que `cp` y después borra el origen (solo si todas las copias han ido bien) |
| `delete <ruta>` | Soft-delete de la última versión |
| `destroy <ruta> --yes` | Borra para siempre el secreto y todo su historial |

Las protecciones son las mismas que en la TUI. `rename`/`cp`/`mv` no pisan
nada sin `--force`. No se puede copiar ni mover una carpeta dentro de sí
misma. No hay borrado de carpetas. `destroy` exige `--yes`.

```sh
vault-tui kv ls acme/apps/
vault-tui kv get acme/approle --field VAULT-ROLE-ID
vault-tui kv put acme/app/db user=app password=@./pass.txt port=5432
vault-tui kv mv acme/carpeta-vieja/ otro-cliente/importado/
```

---

## 9. Cosas a tener en cuenta / limitaciones

- **Solo motores KV v2.** Los de v1 se listan pero no se pueden abrir — no
  tienen versionado, que es gran parte de lo que aporta esta app.
- **Los valores se editan como texto plano.** Vault permite técnicamente
  cualquier escalar JSON como valor; el editor los aplana todos a string.
  Para la inmensa mayoría de secretos (contraseñas, tokens, connection
  strings) no afecta; si un secreto tuviera un valor no-string (número,
  booleano) y lo vuelves a guardar desde aquí, saldrá como string.
- **El renombrado no es atómico** (ver arriba) y **no preserva el
  historial de versiones** del path original.
- **Sin undo/rollback en la UI** para versiones borradas — se puede hacer
  con el CLI de Vault mientras tanto.
- **El token se comparte con el CLI de `vault`** vía `~/.vault-token`. Si
  quieres cerrar sesión del todo: `rm ~/.vault-token` (y opcionalmente
  revocar el token con `vault token revoke -self`).

### 9.1 Logs de depuración

Como la TUI ocupa toda la terminal, no se puede simplemente imprimir por
consola para depurar. Arranca con `--debug-log` (o `VAULT_TUI_DEBUG_LOG`)
apuntando a un fichero, y en otra terminal haz `tail -f` sobre él mientras
usas la app:

```sh
./vault-tui --addr https://vault.example.com --debug-log /tmp/vault-tui.log
# en otra terminal:
tail -f /tmp/vault-tui.log
```

Ahí verás cada tecla pulsada, el resultado de cada filtro (cuántos items
coincidieron) y el detalle de cualquier error de operación contra Vault
(carga de mounts/entradas/secretos, guardado, borrado, renombrado). Sin
`--debug-log`, no se escribe nada (para no ensuciar la pantalla de la TUI).

---

## 10. Problemas frecuentes

| Síntoma | Causa probable | Solución |
|---|---|---|
| Error de conexión / "no Vault address configured" | Falta `--addr` o `VAULT_ADDR` | Pásalo explícitamente |
| El navegador da error de `redirect_uri` no permitida | El puerto usado no está whitelisted en el role OIDC / en tu proveedor OIDC | Usa `--oidc-port` con uno permitido, o pide al admin de Vault que añada `http://localhost:8250/oidc/callback` |
| Se queda esperando el login sin abrir navegador | El comando `open` no encontró un navegador por defecto, o estás en una sesión sin entorno gráfico | Copia manualmente la URL que imprime la terminal y ábrela tú |
| "OIDC login failed: ... role required" o similar | El mount OIDC no tiene rol por defecto | Especifica `--oidc-role <nombre>` |
| "token login failed: ..." | El token pasado con `--token`/`VAULT_TOKEN` no es válido o ha caducado | Genera uno nuevo (p. ej. `vault login`) y vuelve a pasarlo |
| "userpass login failed: ..." / "LDAP login failed: ..." | Usuario/contraseña incorrectos, o el mount no es el que esperas | Revisa `--userpass-mount`/`--ldap-mount` con el admin de Vault |
| Un mount KV v2 no aparece en la lista | El token no tiene permiso de `list` sobre `sys/mounts` o sobre ese path | Revisa la policy asociada a tu usuario/rol en Vault |
| "could not open a new TTY" | Intentaste correr el binario sin una terminal real (p. ej. en background/redirigido) | Ejecútalo directamente en tu terminal, no en background |

---

## 11. Estructura del proyecto (referencia rápida)

```
main.go                    flags/env, bootstrap de auth, arranque de la TUI
internal/vault/
  config.go                 struct de configuración (incluye AuthMethod)
  client.go                 cliente Vault + caché de token + dispatcher de login por método
  oidc.go                   flujo de login OIDC vía navegador
  userpass.go               login compartido para userpass/LDAP
  prompt.go                 prompts de usuario/contraseña por terminal (contraseña sin eco)
  kv.go                     operaciones KV v2 (listar/leer/escribir/borrar/renombrar)
internal/i18n/
  i18n.go                   detección del idioma y traducción (T/N)
  es.go                     catálogo en español (un test comprueba que cubre todos los mensajes)
internal/tui/
  model.go                  modelo raíz, máquina de estados de pantallas
  mounts.go / browse.go / secret.go   pantallas de navegación
  editor.go / newname.go / rename.go / confirm.go   pantallas de escritura
  items.go, messages.go, styles.go    soporte (list.Item, comandos async, estilos)
```
