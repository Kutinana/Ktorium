#!/usr/bin/env python3
from io import BytesIO
import json
import os
from pathlib import Path
import re
import sys
from urllib.error import HTTPError, URLError
from urllib.parse import urlencode, urlsplit
from urllib.request import Request, urlopen
from uuid import UUID
from xml.etree import ElementTree
from zipfile import BadZipFile, ZipFile


PRODUCT_ID = '9P0THN36MFJ7'
STORE_API = 'https://manage.devcenter.microsoft.com'
APP_URL = f'{STORE_API}/v1.0/my/applications/{PRODUCT_ID}'


def request_microsoft(request, operation, *, read_json=True):
    try:
        with urlopen(request, timeout=120) as response:
            if read_json:
                return json.load(response)
    except HTTPError as error:
        with error:
            try:
                details = json.load(error)
            except ValueError:
                details = {}
        code = details.get('error', details.get('code', ''))
        if not isinstance(code, str) or not code.replace('_', '').isalnum():
            code = ''
        identity_error = re.search(r'\bAADSTS\d+\b', str(details.get('error_description', '')))
        diagnostic = identity_error[0] if identity_error else code
        raise ValueError(f'{operation} returned HTTP {error.code} {diagnostic}'.rstrip()) from None
    except (URLError, TimeoutError):
        raise ValueError(f'{operation} could not reach Microsoft.') from None


def authorize():
    try:
        tenant = UUID(os.environ['MICROSOFT_AZURE_AD_TENANT_ID'])
        client = UUID(os.environ['MICROSOFT_AZURE_AD_APPLICATION_CLIENT_ID'])
        secret = os.environ['MICROSOFT_AZURE_AD_APPLICATION_SECRET']
    except (KeyError, ValueError):
        raise ValueError('Configure the Microsoft Entra tenant ID, client ID and client secret.') from None
    if not secret.strip():
        raise ValueError('Configure the Microsoft Entra client secret.')
    token = request_microsoft(Request(
        f'https://login.microsoftonline.com/{tenant}/oauth2/token',
        data=urlencode({
            'grant_type': 'client_credentials',
            'client_id': str(client),
            'client_secret': secret,
            'resource': STORE_API,
        }).encode(),
    ), 'Entra token request')['access_token']
    print('Entra issued a Store access token.', flush=True)
    return {'Authorization': f'Bearer {token}'}


def application_state(headers):
    app = request_microsoft(Request(APP_URL, headers=headers), 'Partner Center product lookup')
    if app.get('id') != PRODUCT_ID:
        raise ValueError('Partner Center returned the wrong Store product.')
    pending = app.get('pendingApplicationSubmission') or {}
    print(f'Store product {PRODUCT_ID} ({app.get("primaryName", "Ktorium")}) is accessible.')
    if pending.get('id'):
        pending = request_microsoft(Request(submission_url(pending['id']), headers=headers),
                                    'Partner Center pending submission lookup')
        print(f'Pending submission {pending["id"]}: {pending["status"]}.')
    else:
        print('No pending submission.')
    published = app.get('lastPublishedApplicationSubmission') or {}
    details = None
    if published.get('id'):
        details = request_microsoft(Request(submission_url(published['id']), headers=headers),
                                    'Partner Center published submission lookup')
        for package in details.get('applicationPackages', []):
            print(f'Published {package.get("architecture", "unknown")} package: '
                  f'{package.get("version", "unknown")}')
    else:
        print('No published submission found.')
    return pending, details


def submission_url(submission_id):
    if not re.fullmatch(r'[0-9]+', submission_id):
        raise ValueError('Partner Center returned an unexpected submission ID.')
    return f'{APP_URL}/submissions/{submission_id}'


def version_parts(version):
    if not isinstance(version, str) or not re.fullmatch(r'[0-9]{1,5}(\.[0-9]{1,5}){3}', version):
        raise ValueError('Expected a four-part Microsoft Store package version.')
    parts = tuple(int(part) for part in version.split('.'))
    if any(part > 65535 for part in parts):
        raise ValueError('Microsoft Store version components must be at most 65535.')
    return parts


def package_version(package):
    identity_path = Path(__file__).parent / 'msix' / 'identity.json'
    identity = json.loads(identity_path.read_text(encoding='utf-8'))
    with ZipFile(package) as archive:
        manifest = ElementTree.fromstring(archive.read('AppxManifest.xml'))
    actual = manifest.find('{http://schemas.microsoft.com/appx/manifest/foundation/windows10}Identity')
    if actual is None or any(actual.get(field) != value for field, value in {
        'Name': identity['name'], 'Publisher': identity['publisher'], 'ProcessorArchitecture': 'x64',
    }.items()):
        raise ValueError('The MSIX identity or architecture does not match Ktorium.')
    version = version_parts(actual.get('Version'))
    if version[0] == 0 or version[3] != 0:
        raise ValueError('The MSIX must have a positive major version and a zero Store revision.')
    return version


def x64_package(package):
    return (package.get('architecture') or '').lower() == 'x64'


def publish(headers, pending, published, package):
    version = package_version(package)
    if pending:
        submitted = {'CommitStarted', 'PreProcessing', 'Certification', 'PendingPublication',
                     'Release', 'Publishing', 'Published'}
        if pending.get('status') in submitted:
            pending_versions = [version_parts(item['version']) for item in pending['applicationPackages']
                                if x64_package(item) and item.get('version')]
            # Partner Center may assign the fourth component after upload.
            if any(version[:3] == other[:3] for other in pending_versions):
                print(f'This x64 package version was already submitted ({pending["id"]}).')
                return
        raise ValueError(f'Partner Center already has submission {pending.get("id", "unknown")}. '
                         'Resolve that submission before retrying this release.')
    if not published:
        raise ValueError('Publish the first Ktorium submission in Partner Center before automating updates.')
    old_versions = [version_parts(item.get('version')) for item in published['applicationPackages']
                    if x64_package(item)]
    if old_versions and version[:3] == max(old_versions)[:3]:
        print('This x64 package version is already published.')
        return
    if old_versions and version < max(old_versions):
        raise ValueError(f'MSIX version {".".join(map(str, version))} is older than the published x64 package.')
    price = (published.get('pricing') or {}).get('priceId')
    if not price or price == 'Base':
        raise ValueError('The Store API did not return a reusable price tier. Review pricing in Partner Center.')

    with BytesIO() as payload:
        with ZipFile(payload, 'w') as archive:
            archive.write(package, arcname=package.name)
        archive_bytes = payload.getvalue()

    # Creating a submission clones the last published metadata. The API rejects a concurrent draft.
    submission = request_microsoft(Request(f'{APP_URL}/submissions', method='POST', headers=headers),
                                   'Create Store submission')
    url = submission_url(submission['id'])
    print(f'Created Store submission {submission["id"]}.', flush=True)
    upload = urlsplit(submission['fileUploadUrl'])
    if upload.scheme != 'https' or not (upload.hostname or '').endswith('.blob.core.windows.net'):
        raise ValueError('Partner Center returned an unexpected Azure Blob upload address.')

    for field in ('id', 'status', 'statusDetails', 'fileUploadUrl'):
        submission.pop(field, None)
    for item in submission['applicationPackages']:
        if x64_package(item):
            item['fileStatus'] = 'PendingDelete'
    submission['applicationPackages'].append({
        'fileName': package.name, 'fileStatus': 'PendingUpload',
        'minimumDirectXVersion': 'None', 'minimumSystemRam': 'None',
    })
    request_microsoft(Request(url, method='PUT', data=json.dumps(submission).encode(),
                              headers={**headers, 'Content-Type': 'application/json'}),
                      'Update Store submission package')
    request_microsoft(Request(upload.geturl(), method='PUT', data=archive_bytes,
                              headers={'x-ms-blob-type': 'BlockBlob', 'Content-Type': 'application/zip'}),
                      'Upload MSIX to Partner Center', read_json=False)
    result = request_microsoft(Request(f'{url}/commit', method='POST', headers=headers),
                               'Send Store submission to certification')
    print(f'Partner Center submission status: {result["status"]}.')


if __name__ == '__main__':
    try:
        if len(sys.argv) > 2:
            raise ValueError('Usage: python3 scripts/microsoft-store.py [package.msix]')
        seller = os.environ.get('MICROSOFT_PUBLISHER_ID', '')
        print(f'Publisher ID secret is numeric: {seller.isascii() and seller.isdecimal()}', flush=True)
        headers = authorize()
        pending, published = application_state(headers)
        if len(sys.argv) == 2:
            publish(headers, pending, published, Path(sys.argv[1]))
    except (OSError, ValueError, KeyError, BadZipFile, ElementTree.ParseError) as error:
        sys.exit(f'Microsoft Store operation failed: {error}')
